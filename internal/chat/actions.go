package chat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

type Action struct {
	ID, Kind, Body, JID, TargetWAID, Sender, Conversation string
	Revision                                              int64
	Group                                                 bool
	Scope                                                 Scope
	Claims                                                access.Claims
}

func validAction(kind, body string) bool {
	switch kind {
	case "edit":
		return validBody(body)
	case "revoke":
		return body == ""
	case "reaction":
		return utf8.ValidString(body) && utf8.RuneCountInString(body) <= 16 &&
			!strings.ContainsFunc(body, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	}
	return false
}

// actionTarget checks the target in the same account and enforces ownership
// for edits and revocations. Restricted messages cannot be acted upon.
func actionTarget(ctx context.Context, tx pgx.Tx, n Scope, target, kind, actor string, groupAllowed bool) (Action, error) {
	var a Action
	a.Scope = n
	var direction, source, owner, content, state string
	var sent *time.Time
	err := tx.QueryRow(ctx, `SELECT v.chat_jid,v.id::text,v.is_group,m.wa_id,m.sender_ref,m.direction,m.source,
		coalesce(m.actor_ref,''),m.content_kind,m.status,m.sent_at,m.revision
		FROM gateway.messages m JOIN gateway.conversations v ON v.application_id=m.application_id
		AND v.tenant_id=m.tenant_id AND v.account_id=m.account_id AND v.id=m.conversation_id
		JOIN gateway.accounts n ON n.application_id=m.application_id AND n.tenant_id=m.tenant_id AND n.id=m.account_id
		WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND m.id=$4
		AND n.ownership_state='active' AND (NOT v.is_group OR $5)`, n.App, n.Tenant, n.Account, target, groupAllowed).
		Scan(&a.JID, &a.Conversation, &a.Group, &a.TargetWAID, &a.Sender, &direction, &source, &owner, &content, &state, &sent, &a.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	if state != "sent" && state != "received" || content == "revoked" || content == "expired" ||
		content == "view_once" || content == "ephemeral" {
		return a, ErrNotFound
	}
	if kind != "reaction" && (direction != "outbound" || source != "apderis" || owner != actor) {
		return a, access.ErrDenied
	}
	if kind == "edit" && (content != "text" || sent == nil || time.Since(*sent) >= 20*time.Minute) {
		return a, ErrConflict
	}
	a.Kind = kind
	return a, nil
}

func (s *Store) QueueAction(ctx context.Context, c access.Claims, target, kind, body, key string) (string, error) {
	if !c.Has("whatsapp.view") || !c.Has("whatsapp.send") {
		return "", access.ErrDenied
	}
	if _, err := uuid.Parse(target); err != nil || !validAction(kind, body) || len(key) < 1 || len(key) > 128 {
		return "", ErrInput
	}
	for _, ch := range key {
		if ch < 33 || ch > 126 {
			return "", ErrInput
		}
	}
	kh := sha256.Sum256([]byte(key))
	ph := sha256.Sum256([]byte(target + "\x00" + kind + "\x00" + body))
	auth, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	var id string
	err = s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,21))", n.App.String()+":"+n.Tenant.String()+":"+n.Account.String()+":"+c.User+":"+key); err != nil {
			return err
		}
		var existing []byte
		err := tx.QueryRow(ctx, "SELECT id::text,payload_hash FROM gateway.message_actions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND actor_ref=$4 AND key_hash=$5", n.App, n.Tenant, n.Account, c.User, kh[:]).Scan(&id, &existing)
		if err == nil {
			if string(existing) != string(ph[:]) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !access.HasIntrospection(ctx, tx, n.App) {
			return access.ErrDenied
		}
		if _, err = actionTarget(ctx, tx, n, target, kind, c.User, c.Has("whatsapp.group")); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO gateway.message_actions(application_id,tenant_id,account_id,message_id,
			actor_ref,auth_claims,key_hash,payload_hash,kind,body,status,expires_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'queued',clock_timestamp()+interval '15 minutes') RETURNING id::text`,
			n.App, n.Tenant, n.Account, target, c.User, auth, kh[:], ph[:], kind, body).Scan(&id)
	})
	return id, err
}

func (s *Store) ActionStatus(ctx context.Context, c access.Claims, id string) (string, error) {
	if !c.Has("whatsapp.view") || !c.Has("whatsapp.send") {
		return "", access.ErrDenied
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", ErrInput
	}
	var state string
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		err := tx.QueryRow(ctx, `SELECT a.status FROM gateway.message_actions a JOIN gateway.messages m
			ON m.application_id=a.application_id AND m.tenant_id=a.tenant_id AND m.account_id=a.account_id AND m.id=a.message_id
			JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id
			AND v.account_id=m.account_id AND v.id=m.conversation_id WHERE a.application_id=$1 AND a.tenant_id=$2
			AND a.account_id=$3 AND a.id=$4 AND a.actor_ref=$5 AND (NOT v.is_group OR $6)`,
			n.App, n.Tenant, n.Account, id, c.User, c.Has("whatsapp.group")).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return state, err
}

func (s *Store) claimAction(ctx context.Context, app pgtype.UUID) (*Action, error) {
	var result *Action
	err := access.Scoped(ctx, s.DB, app, func(tx pgx.Tx) error {
		// A worker may have stopped after sending. Preserve uncertainty.
		if _, err := tx.Exec(ctx, "UPDATE gateway.message_actions SET status='unknown',body='' WHERE application_id=$1 AND status='sending' AND started_at<clock_timestamp()-interval '2 minutes'", app); err != nil {
			return err
		}
		var a Action
		a.Scope.App = app
		var target, actor, kind, body string
		var auth []byte
		var expired bool
		err := tx.QueryRow(ctx, `SELECT a.tenant_id,a.account_id,a.id::text,a.message_id::text,a.actor_ref,a.kind,a.body,a.auth_claims,
			a.expires_at<=clock_timestamp() FROM gateway.message_actions a WHERE a.application_id=$1 AND a.status='queued'
			AND a.available_at<=clock_timestamp() AND NOT EXISTS(SELECT 1 FROM gateway.messages m WHERE m.application_id=a.application_id
			AND m.tenant_id=a.tenant_id AND m.account_id=a.account_id AND m.status='sending')
			AND NOT EXISTS(SELECT 1 FROM gateway.message_actions b WHERE b.application_id=a.application_id AND b.tenant_id=a.tenant_id
			AND b.account_id=a.account_id AND b.status='sending') ORDER BY a.created_at,a.id FOR UPDATE OF a SKIP LOCKED LIMIT 1`, app).
			Scan(&a.Scope.Tenant, &a.Scope.Account, &a.ID, &target, &actor, &kind, &body, &auth, &expired)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var locked bool
		if err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,2))", app.String()+":"+a.Scope.Tenant.String()+":"+a.Scope.Account.String()).Scan(&locked); err != nil || !locked {
			return err
		}
		var busy bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND status='sending')
			OR EXISTS(SELECT 1 FROM gateway.message_actions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND status='sending')`,
			app, a.Scope.Tenant, a.Scope.Account).Scan(&busy); err != nil || busy {
			return err
		}
		state := "sending"
		if expired {
			state = "expired"
		} else if json.Unmarshal(auth, &a.Claims) != nil || ScopeOf(a.Claims) != a.Scope || !a.Claims.Has("whatsapp.send") ||
			!a.Claims.Has("whatsapp.view") || !access.HasIntrospection(ctx, tx, app) || access.CheckGrant(ctx, tx, a.Claims) != nil {
			state = "cancelled"
		} else {
			t, e := actionTarget(ctx, tx, a.Scope, target, kind, actor, a.Claims.Has("whatsapp.group"))
			if errors.Is(e, ErrNotFound) || errors.Is(e, ErrConflict) || errors.Is(e, access.ErrDenied) {
				state = "cancelled"
			} else if e != nil {
				return e
			} else {
				t.ID, t.Body, t.Claims = a.ID, body, a.Claims
				a = t
			}
		}
		if state == "sending" {
			result = &a
		}
		_, err = tx.Exec(ctx, "UPDATE gateway.message_actions SET status=$3,started_at=CASE WHEN $3='sending' THEN clock_timestamp() ELSE NULL END,body=CASE WHEN $3='sending' THEN body ELSE '' END WHERE application_id=$1 AND id=$2", app, a.ID, state)
		return err
	})
	return result, err
}

func (s *Store) finishAction(ctx context.Context, a Action, state string) error {
	return access.Scoped(ctx, s.DB, a.Scope.App, func(tx pgx.Tx) error {
		var target string
		err := tx.QueryRow(ctx, `UPDATE gateway.message_actions SET status=$5,
			body=CASE WHEN $5='queued' THEN body ELSE '' END,started_at=NULL,
			available_at=CASE WHEN $5='queued' THEN clock_timestamp()+interval '15 seconds' ELSE available_at END
			WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 AND status='sending'
			RETURNING message_id::text`, a.Scope.App, a.Scope.Tenant, a.Scope.Account, a.ID, state).Scan(&target)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || state != "sent" {
			return err
		}
		var revision int64
		var status string
		if err = tx.QueryRow(ctx, "SELECT revision,status FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 FOR UPDATE",
			a.Scope.App, a.Scope.Tenant, a.Scope.Account, target).Scan(&revision, &status); err != nil {
			return err
		}
		if revision != a.Revision {
			return nil // An incoming change already superseded this action.
		}
		event := "message.status"
		switch a.Kind {
		case "edit", "revoke":
			kind, body := "text", a.Body
			event = "message.edited"
			if a.Kind == "revoke" {
				kind, body, event = "revoked", "", "message.revoked"
			}
			if _, err = tx.Exec(ctx, `UPDATE gateway.messages SET body=$5,content_kind=$6,mutation_at=clock_timestamp(),
				revision=revision+1 WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4`,
				a.Scope.App, a.Scope.Tenant, a.Scope.Account, target, body, kind); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "DELETE FROM gateway.media_descriptors WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4",
				a.Scope.App, a.Scope.Tenant, a.Scope.Account, target); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "DELETE FROM gateway.message_reactions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4",
				a.Scope.App, a.Scope.Tenant, a.Scope.Account, target); err != nil {
				return err
			}
		case "reaction":
			if a.Body == "" {
				_, err = tx.Exec(ctx, "DELETE FROM gateway.message_reactions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4",
					a.Scope.App, a.Scope.Tenant, a.Scope.Account, target)
			} else {
				_, err = tx.Exec(ctx, `INSERT INTO gateway.message_reactions(application_id,tenant_id,account_id,message_id,reaction)
					VALUES($1,$2,$3,$4,$5) ON CONFLICT(application_id,tenant_id,account_id,message_id)
					DO UPDATE SET reaction=EXCLUDED.reaction`, a.Scope.App, a.Scope.Tenant, a.Scope.Account, target, a.Body)
			}
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "UPDATE gateway.messages SET revision=revision+1 WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4",
				a.Scope.App, a.Scope.Tenant, a.Scope.Account, target); err != nil {
				return err
			}
		}
		return emit(ctx, tx, a.Scope, a.Group, event, map[string]string{"message_id": target, "conversation_id": a.Conversation, "status": status})
	})
}

func (s *Store) refreshAction(ctx context.Context, a *Action) error {
	return access.Scoped(ctx, s.DB, a.Scope.App, func(tx pgx.Tx) error {
		var target string
		if err := tx.QueryRow(ctx, "SELECT message_id::text FROM gateway.message_actions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 AND status='sending'",
			a.Scope.App, a.Scope.Tenant, a.Scope.Account, a.ID).Scan(&target); err != nil {
			return err
		}
		current, err := actionTarget(ctx, tx, a.Scope, target, a.Kind, a.Claims.User, a.Claims.Has("whatsapp.group"))
		if err != nil {
			return err
		}
		if current.Revision != a.Revision {
			return ErrConflict
		}
		return nil
	})
}

// RunActions serializes message controls with ordinary sends per account.
func (s *Store) RunActions(ctx context.Context, send func(context.Context, Action) (bool, error), warn func(string)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		apps, err := storage.New(s.DB).ListApplications(ctx)
		if err != nil && ctx.Err() == nil {
			warn("action_list_failed")
		}
		for _, app := range apps {
			a, err := s.claimAction(ctx, app)
			if err != nil {
				if ctx.Err() == nil {
					warn("action_claim_failed")
				}
				continue
			}
			if a == nil {
				continue
			}
			state := "sent"
			if err = access.Introspect(ctx, s.DB, a.Claims, true); err != nil {
				state = "queued"
				if errors.Is(err, access.ErrDenied) {
					state = "cancelled"
				} else {
					warn("action_access_unavailable")
				}
			} else if err = s.refreshAction(ctx, a); err != nil {
				state = "queued"
				if errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) || errors.Is(err, access.ErrDenied) || errors.Is(err, pgx.ErrNoRows) {
					state = "cancelled"
				} else {
					warn("action_target_unavailable")
				}
			} else {
				sendCtx, cancel := context.WithTimeout(ctx, 80*time.Second)
				attempted, sendErr := send(sendCtx, *a)
				cancel()
				if !attempted {
					state = "queued"
				} else if sendErr != nil {
					state = "unknown"
				}
			}
			saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = s.finishAction(saveCtx, *a, state)
			cancel()
			if err != nil {
				warn("action_finish_failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
