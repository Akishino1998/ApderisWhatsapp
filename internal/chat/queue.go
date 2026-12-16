package chat

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

func (s *Store) Cancel(ctx context.Context, c access.Claims, id string) error {
	if !c.Has("whatsapp.send") || !c.Has("whatsapp.view") {
		return access.ErrDenied
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrInput
	}
	return s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		var j Job
		j.ID = id
		var state, actor string
		err := tx.QueryRow(ctx, "SELECT m.status,coalesce(m.actor_ref,''),m.conversation_id::text,v.is_group FROM gateway.messages m JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id AND v.account_id=m.account_id AND v.id=m.conversation_id WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND m.id=$4 FOR UPDATE OF m", n.App, n.Tenant, n.Account, id).Scan(&state, &actor, &j.Conversation, &j.Group)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if actor != c.User || (j.Group && !c.Has("whatsapp.group")) {
			return ErrNotFound
		}
		if state == "cancelled" {
			return nil
		}
		if state != "queued" && state != "scheduled" {
			return ErrConflict
		}
		if _, err = tx.Exec(ctx, "UPDATE gateway.messages SET status='cancelled',revision=revision+1 WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4", n.App, n.Tenant, n.Account, id); err != nil {
			return err
		}
		return emit(ctx, tx, n, j.Group, "message.status", map[string]string{"conversation_id": j.Conversation, "message_id": id, "status": "cancelled"})
	})
}

type Job struct {
	Scope                             Scope
	ID, Conversation, JID, WAID, Body string
	Group                             bool
	Scheduled                         bool
	Authorization                     access.Claims
	DispatchRef, Category             string
	Reply                             *ReplyTarget
	ForwardFrom                       string
	ForwardRevision                   int64
}

type ReplyTarget struct {
	ID, Sender, Text string
}

func status(ctx context.Context, tx pgx.Tx, n Scope, j Job, state string) error {
	tag, err := tx.Exec(ctx, "UPDATE gateway.messages SET status=$5,revision=revision+1,body=CASE WHEN forward_from IS NOT NULL AND $5 IN ('sent','unknown') AND $6<>'' THEN $6 ELSE body END,sent_at=CASE WHEN $5='sent' THEN coalesce(sent_at,clock_timestamp()) ELSE sent_at END,started_at=CASE WHEN $5='sending' THEN clock_timestamp() ELSE NULL END,available_at=CASE WHEN $5 IN ('queued','scheduled') THEN greatest(available_at,clock_timestamp()+interval '15 seconds') ELSE available_at END WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 AND status='sending'", n.App, n.Tenant, n.Account, j.ID, state, j.Body)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return emit(ctx, tx, n, j.Group, "message.status", map[string]string{"conversation_id": j.Conversation, "message_id": j.ID, "status": state})
}

func (s *Store) claim(ctx context.Context, app pgtype.UUID) (*Job, error) {
	var result *Job
	err := access.Scoped(ctx, s.DB, app, func(tx pgx.Tx) error {
		var j Job
		j.Scope.App = app
		var auth []byte
		var dispatch, category, reply, forward *string
		var forwardRevision *int64
		var state string
		var expired, active bool
		err := tx.QueryRow(ctx, "SELECT m.tenant_id,m.account_id,m.id::text,m.conversation_id::text,c.chat_jid,m.wa_id,m.body,c.is_group,m.auth_claims,m.status,m.expires_at<=clock_timestamp(),a.ownership_state='active',m.dispatch_ref::text,m.category,m.reply_to::text,m.forward_from::text,m.forward_revision FROM gateway.messages m JOIN gateway.conversations c ON c.application_id=m.application_id AND c.tenant_id=m.tenant_id AND c.account_id=m.account_id AND c.id=m.conversation_id JOIN gateway.accounts a ON a.application_id=m.application_id AND a.tenant_id=m.tenant_id AND a.id=m.account_id WHERE m.application_id=$1 AND ((m.status IN ('queued','scheduled') AND m.available_at<=clock_timestamp() AND NOT EXISTS(SELECT 1 FROM gateway.messages busy WHERE busy.application_id=m.application_id AND busy.tenant_id=m.tenant_id AND busy.account_id=m.account_id AND busy.status='sending')) OR (m.status='sending' AND m.started_at<clock_timestamp()-interval '2 minutes')) ORDER BY m.business_at,m.id FOR UPDATE OF m SKIP LOCKED LIMIT 1", app).Scan(&j.Scope.Tenant, &j.Scope.Account, &j.ID, &j.Conversation, &j.JID, &j.WAID, &j.Body, &j.Group, &auth, &state, &expired, &active, &dispatch, &category, &reply, &forward, &forwardRevision)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if state == "sending" {
			return status(ctx, tx, j.Scope, j, "unknown")
		}
		var locked, busy bool
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,2))", j.Scope.App.String()+":"+j.Scope.Tenant.String()+":"+j.Scope.Account.String()).Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return nil
		}
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND status='sending') OR EXISTS(SELECT 1 FROM gateway.message_actions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND status='sending')", j.Scope.App, j.Scope.Tenant, j.Scope.Account).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return nil
		}
		next := "sending"
		var c access.Claims
		j.Scheduled = state == "scheduled"
		if dispatch != nil && category != nil {
			j.DispatchRef = *dispatch
			j.Category = *category
		}
		if reply != nil {
			var target ReplyTarget
			err := tx.QueryRow(ctx, "SELECT wa_id,sender_ref,body FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND conversation_id=$4 AND id=$5 AND content_kind='text' AND status IN ('sent','received')", j.Scope.App, j.Scope.Tenant, j.Scope.Account, j.Conversation, *reply).Scan(&target.ID, &target.Sender, &target.Text)
			if errors.Is(err, pgx.ErrNoRows) {
				active = false
			} else if err != nil {
				return err
			} else {
				j.Reply = &target
			}
		}
		check := access.Check
		if j.Scheduled {
			check = access.CheckGrant
		}
		if expired {
			next = "expired"
		} else if !active || (j.DispatchRef == "" && (json.Unmarshal(auth, &c) != nil || ScopeOf(c) != j.Scope || !c.Has("whatsapp.send") ||
			(j.Group && !c.Has("whatsapp.group")) || (j.Scheduled && !access.HasIntrospection(ctx, tx, app)) || check(ctx, tx, c) != nil)) {
			next = "cancelled"
		}
		if next == "sending" && forward != nil && forwardRevision != nil {
			j.ForwardFrom, j.ForwardRevision = *forward, *forwardRevision
			body, revision, e := forwardText(ctx, tx, j.Scope, *forward, c.Has("whatsapp.group"))
			if errors.Is(e, ErrNotFound) || (e == nil && revision != *forwardRevision) {
				next = "cancelled"
			} else if e != nil {
				return e
			} else {
				j.Body = body
			}
		}
		tag, err := tx.Exec(ctx, "UPDATE gateway.messages SET status=$5,revision=revision+1,started_at=CASE WHEN $5='sending' THEN clock_timestamp() ELSE NULL END WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 AND status=$6", app, j.Scope.Tenant, j.Scope.Account, j.ID, next, state)
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		if err := emit(ctx, tx, j.Scope, j.Group, "message.status", map[string]string{"conversation_id": j.Conversation, "message_id": j.ID, "status": next}); err != nil {
			return err
		}
		if next == "sending" {
			j.Authorization = c
			result = &j
		}
		return nil
	})
	return result, err
}

func (s *Store) finish(ctx context.Context, j Job, state string) error {
	return access.Scoped(ctx, s.DB, j.Scope.App, func(tx pgx.Tx) error { return status(ctx, tx, j.Scope, j, state) })
}

func (s *Store) refreshReply(ctx context.Context, j *Job) error {
	return access.Scoped(ctx, s.DB, j.Scope.App, func(tx pgx.Tx) error {
		var target ReplyTarget
		err := tx.QueryRow(ctx, `SELECT target.wa_id,target.sender_ref,target.body FROM gateway.messages m
			JOIN gateway.messages target ON target.application_id=m.application_id AND target.tenant_id=m.tenant_id
			AND target.account_id=m.account_id AND target.conversation_id=m.conversation_id AND target.id=m.reply_to
			WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND m.id=$4
			AND target.content_kind='text' AND target.status IN ('sent','received')`,
			j.Scope.App, j.Scope.Tenant, j.Scope.Account, j.ID).Scan(&target.ID, &target.Sender, &target.Text)
		if err == nil {
			j.Reply = &target
		}
		return err
	})
}

// Run processes durable jobs. An attempted send with no acknowledgement is
// never retried automatically. Multiple workers can claim distinct rows.
func (s *Store) Run(ctx context.Context, send func(context.Context, Job) (bool, error), warn func(string)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		apps, err := storage.New(s.DB).ListApplications(ctx)
		if err != nil && ctx.Err() == nil {
			warn("queue_list_failed")
		}
		for _, app := range apps {
			j, err := s.claim(ctx, app)
			if err != nil {
				if ctx.Err() == nil {
					warn("queue_claim_failed")
				}
				continue
			}
			if j == nil {
				continue
			}
			var authorizationErr error
			if j.DispatchRef != "" {
				authorizationErr = AuthorizeDispatch(ctx, s.DB, *j)
			} else {
				authorizationErr = access.Introspect(ctx, s.DB, j.Authorization, j.Scheduled)
			}
			if err := authorizationErr; err != nil {
				state := "queued"
				if j.Scheduled {
					state = "scheduled"
				}
				if errors.Is(err, access.ErrDenied) {
					state = "cancelled"
				}
				saveCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
				_ = s.finish(saveCtx, *j, state)
				stop()
				continue
			}
			if j.Reply != nil {
				if err := s.refreshReply(ctx, j); err != nil {
					state := "queued"
					if j.Scheduled {
						state = "scheduled"
					}
					if errors.Is(err, pgx.ErrNoRows) {
						state = "cancelled"
					}
					saveCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
					_ = s.finish(saveCtx, *j, state)
					stop()
					continue
				}
			}
			if j.ForwardFrom != "" {
				if err := s.refreshForward(ctx, j); err != nil {
					state := "queued"
					if errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) {
						state = "cancelled"
					}
					saveCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
					_ = s.finish(saveCtx, *j, state)
					stop()
					continue
				}
			}
			sendCtx, cancel := context.WithTimeout(ctx, 80*time.Second)
			attempted, sendErr := send(sendCtx, *j)
			cancel()
			state := "sent"
			if !attempted {
				state = "queued"
				if j.Scheduled {
					state = "scheduled"
				}
			} else if sendErr != nil {
				state = "unknown"
			}
			saveCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			err = s.finish(saveCtx, *j, state)
			stop()
			if err != nil {
				warn("queue_result_save_failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
