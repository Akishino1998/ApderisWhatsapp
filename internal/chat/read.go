package chat

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

// Viewed records only the messages explicitly reported as visible by the user.
func (s *Store) Viewed(ctx context.Context, c access.Claims, conv string, ids []string) error {
	if !c.Has("whatsapp.view") {
		return access.ErrDenied
	}
	if _, err := uuid.Parse(conv); err != nil || len(ids) == 0 || len(ids) > 100 {
		return ErrInput
	}
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return ErrInput
		}
	}
	claims, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		var group, active bool
		err := tx.QueryRow(ctx, "SELECT v.is_group,a.ownership_state='active' FROM gateway.conversations v JOIN gateway.accounts a ON a.application_id=v.application_id AND a.tenant_id=v.tenant_id AND a.id=v.account_id WHERE v.application_id=$1 AND v.tenant_id=$2 AND v.account_id=$3 AND v.id=$4", n.App, n.Tenant, n.Account, conv).Scan(&group, &active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && group && !c.Has("whatsapp.group")) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		for _, id := range ids {
			var eligible bool
			err = tx.QueryRow(ctx, "SELECT direction='inbound' AND content_kind NOT IN ('view_once','ephemeral','revoked') FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND conversation_id=$4 AND id=$5", n.App, n.Tenant, n.Account, conv, id).Scan(&eligible)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "INSERT INTO gateway.message_views(application_id,tenant_id,account_id,message_id,user_ref) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", n.App, n.Tenant, n.Account, id, c.User); err != nil {
				return err
			}
			if active && eligible {
				if _, err = tx.Exec(ctx, "INSERT INTO gateway.read_jobs(application_id,tenant_id,account_id,message_id,claims) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", n.App, n.Tenant, n.Account, id, claims); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

type ReadJob struct {
	Scope                  Scope
	ID, Chat, Sender, WAID string
	Authorization          access.Claims
}

func (s *Store) claimRead(ctx context.Context, app pgtype.UUID) (*ReadJob, error) {
	var job *ReadJob
	err := access.Scoped(ctx, s.DB, app, func(tx pgx.Tx) error {
		j := ReadJob{Scope: Scope{App: app}}
		var claims []byte
		err := tx.QueryRow(ctx, "SELECT r.tenant_id,r.account_id,r.message_id::text,v.chat_jid,m.sender_ref,m.wa_id,r.claims FROM gateway.read_jobs r JOIN gateway.messages m ON m.application_id=r.application_id AND m.tenant_id=r.tenant_id AND m.account_id=r.account_id AND m.id=r.message_id JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id AND v.account_id=m.account_id AND v.id=m.conversation_id WHERE r.application_id=$1 AND NOT r.done AND r.available_at<=clock_timestamp() ORDER BY r.available_at FOR UPDATE OF r SKIP LOCKED LIMIT 1", app).Scan(&j.Scope.Tenant, &j.Scope.Account, &j.ID, &j.Chat, &j.Sender, &j.WAID, &claims)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if json.Unmarshal(claims, &j.Authorization) != nil {
			return errors.New("invalid_read_grant")
		}
		_, err = tx.Exec(ctx, "UPDATE gateway.read_jobs SET attempts=attempts+1,available_at=clock_timestamp()+interval '30 seconds' WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4", app, j.Scope.Tenant, j.Scope.Account, j.ID)
		job = &j
		return err
	})
	return job, err
}

// RunReads retries idempotent WhatsApp read receipts while the viewer remains authorized.
func (s *Store) RunReads(ctx context.Context, send func(context.Context, ReadJob) error, warn func(string)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		apps, err := storage.New(s.DB).ListApplications(ctx)
		if err != nil && ctx.Err() == nil {
			warn("read_list_failed")
		}
		for _, app := range apps {
			j, err := s.claimRead(ctx, app)
			if err != nil {
				if ctx.Err() == nil {
					warn("read_claim_failed")
				}
				continue
			}
			if j == nil {
				continue
			}
			done := false
			err = access.VerifyReadGrant(ctx, s.DB, j.Authorization)
			if errors.Is(err, access.ErrDenied) {
				done = true
			} else if err == nil {
				sendCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
				done = send(sendCtx, *j) == nil
				cancel()
			}
			if done {
				err = access.Scoped(ctx, s.DB, app, func(tx pgx.Tx) error {
					_, err := tx.Exec(ctx, "UPDATE gateway.read_jobs SET done=true WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4", app, j.Scope.Tenant, j.Scope.Account, j.ID)
					return err
				})
				if err != nil && ctx.Err() == nil {
					warn("read_complete_failed")
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
