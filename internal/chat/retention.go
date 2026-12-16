package chat

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

// SweepRetention applies the latest effective entitlement. Null limits leave
// the corresponding data untouched.
func (s *Store) SweepRetention(ctx context.Context, app pgtype.UUID) error {
	return access.Scoped(ctx, s.DB, app, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM gateway.media_descriptors d USING gateway.messages m
			WHERE d.application_id=$1 AND m.application_id=d.application_id AND m.tenant_id=d.tenant_id AND m.account_id=d.account_id AND m.id=d.message_id
			AND EXISTS(SELECT 1 FROM (SELECT media_days FROM gateway.entitlements e WHERE e.application_id=d.application_id AND e.tenant_id=d.tenant_id AND e.effective_at<=clock_timestamp() ORDER BY version DESC LIMIT 1) e WHERE e.media_days IS NOT NULL AND m.business_at<clock_timestamp()-make_interval(days=>e.media_days))`, app)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT m.tenant_id,m.account_id,m.id::text,m.conversation_id::text,v.is_group
			FROM gateway.messages m JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id AND v.account_id=m.account_id AND v.id=m.conversation_id
			JOIN LATERAL (SELECT message_days FROM gateway.entitlements e WHERE e.application_id=m.application_id AND e.tenant_id=m.tenant_id AND e.effective_at<=clock_timestamp() ORDER BY version DESC LIMIT 1) e ON true
			WHERE m.application_id=$1 AND e.message_days IS NOT NULL AND m.business_at<clock_timestamp()-make_interval(days=>e.message_days)
			AND m.content_kind NOT IN ('expired','revoked') AND m.status NOT IN ('queued','scheduled','sending','unknown')
			ORDER BY m.business_at FOR UPDATE OF m SKIP LOCKED LIMIT 100`, app)
		if err != nil {
			return err
		}
		type item struct {
			n        Scope
			id, conv string
			group    bool
		}
		var items []item
		for rows.Next() {
			x := item{n: Scope{App: app}}
			if err = rows.Scan(&x.n.Tenant, &x.n.Account, &x.id, &x.conv, &x.group); err != nil {
				rows.Close()
				return err
			}
			items = append(items, x)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, x := range items {
			if _, err = tx.Exec(ctx, "DELETE FROM gateway.message_reactions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4", app, x.n.Tenant, x.n.Account, x.id); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "DELETE FROM gateway.media_descriptors WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4", app, x.n.Tenant, x.n.Account, x.id); err != nil {
				return err
			}
			tag, e := tx.Exec(ctx, "UPDATE gateway.messages SET body='',content_kind='expired',auth_claims=NULL,revision=revision+1 WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4", app, x.n.Tenant, x.n.Account, x.id)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return errors.New("retention_update_failed")
			}
			if err = emit(ctx, tx, x.n, x.group, "message.expired", map[string]string{"message_id": x.id, "conversation_id": x.conv}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) RunRetention(ctx context.Context, warn func(string)) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		apps, err := storage.New(s.DB).ListApplications(ctx)
		if err != nil && ctx.Err() == nil {
			warn("retention_list_failed")
		}
		for _, app := range apps {
			if err = s.SweepRetention(ctx, app); err != nil && ctx.Err() == nil {
				warn("retention_sweep_failed")
			}
			if err = s.SweepMediaCache(ctx, app); err != nil && ctx.Err() == nil {
				warn("media_cache_sweep_failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
