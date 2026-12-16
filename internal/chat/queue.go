package chat

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

type Job struct {
	Scope                             Scope
	ID, Conversation, JID, WAID, Body string
	Group                             bool
	Authorization                     access.Claims
}

func status(ctx context.Context, tx pgx.Tx, n Scope, j Job, state string) error {
	tag, err := tx.Exec(ctx, "UPDATE gateway.messages SET status=$5,started_at=CASE WHEN $5='sending' THEN clock_timestamp() ELSE NULL END WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 AND status='sending'", n.App, n.Tenant, n.Account, j.ID, state)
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
		var state string
		var expired, active bool
		err := tx.QueryRow(ctx, "SELECT m.tenant_id,m.account_id,m.id::text,m.conversation_id::text,c.chat_jid,m.wa_id,m.body,c.is_group,m.auth_claims,m.status,m.expires_at<=clock_timestamp(),a.ownership_state='active' FROM gateway.messages m JOIN gateway.conversations c ON c.application_id=m.application_id AND c.tenant_id=m.tenant_id AND c.account_id=m.account_id AND c.id=m.conversation_id JOIN gateway.accounts a ON a.application_id=m.application_id AND a.tenant_id=m.tenant_id AND a.id=m.account_id WHERE m.application_id=$1 AND (m.status='queued' OR (m.status='sending' AND m.started_at<clock_timestamp()-interval '2 minutes')) ORDER BY m.business_at,m.id FOR UPDATE OF m SKIP LOCKED LIMIT 1", app).Scan(&j.Scope.Tenant, &j.Scope.Account, &j.ID, &j.Conversation, &j.JID, &j.WAID, &j.Body, &j.Group, &auth, &state, &expired, &active)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if state == "sending" {
			return status(ctx, tx, j.Scope, j, "unknown")
		}
		next := "sending"
		var c access.Claims
		if expired {
			next = "expired"
		} else if !active || json.Unmarshal(auth, &c) != nil || !c.Has("whatsapp.send") ||
			(j.Group && !c.Has("whatsapp.group")) || access.Check(ctx, tx, c) != nil {
			next = "cancelled"
		}
		tag, err := tx.Exec(ctx, "UPDATE gateway.messages SET status=$5,started_at=CASE WHEN $5='sending' THEN clock_timestamp() ELSE NULL END WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 AND status='queued'", app, j.Scope.Tenant, j.Scope.Account, j.ID, next)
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
			if err := access.Introspect(ctx, s.DB, j.Authorization); err != nil {
				state := "queued"
				if errors.Is(err, access.ErrDenied) {
					state = "cancelled"
				}
				saveCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
				_ = s.finish(saveCtx, *j, state)
				stop()
				continue
			}
			sendCtx, cancel := context.WithTimeout(ctx, 80*time.Second)
			attempted, sendErr := send(sendCtx, *j)
			cancel()
			state := "sent"
			if !attempted {
				state = "queued"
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
