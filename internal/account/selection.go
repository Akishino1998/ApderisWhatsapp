package account

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var ErrSelection = errors.New("account_selection_conflict")

// SelectAccounts records the owner's ordered choices for a pending downgrade.
// The caller must run this in an application-scoped transaction.
func SelectAccounts(ctx context.Context, q *storage.Queries, app, tenant pgtype.UUID, version int64, actor string, ids []pgtype.UUID) error {
	if _, err := q.LockTenant(ctx, storage.LockTenantParams{ApplicationID: app, ID: tenant}); err != nil {
		return err
	}
	policy, err := q.LatestEntitlement(ctx, storage.LatestEntitlementParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return err
	}
	if policy.Version != version || !policy.DowngradeDeadline.Valid || len(ids) == 0 || len(ids) > int(policy.MaxAccounts) {
		return ErrSelection
	}
	open, err := q.IsDowngradeOpen(ctx, storage.IsDowngradeOpenParams{ApplicationID: app, TenantID: tenant, Version: version})
	if err != nil {
		return err
	}
	if !open {
		return ErrSelection
	}
	active, err := q.ListActiveAccounts(ctx, storage.ListActiveAccountsParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return err
	}
	allowed := make(map[pgtype.UUID]bool)
	for _, a := range active {
		allowed[a.ID] = true
	}
	seen := make(map[pgtype.UUID]bool)
	for _, id := range ids {
		if !allowed[id] || seen[id] {
			return ErrSelection
		}
		seen[id] = true
	}
	scope := storage.DeleteSelectionsParams{ApplicationID: app, TenantID: tenant, EntitlementVersion: version}
	if err := q.DeleteSelections(ctx, scope); err != nil {
		return err
	}
	for i, id := range ids {
		if err := q.InsertSelection(ctx, storage.InsertSelectionParams{ApplicationID: app, TenantID: tenant,
			EntitlementVersion: version, AccountID: id, Position: int32(i), SelectedBy: actor}); err != nil {
			return err
		}
	}
	return nil
}

// EnforceDowngrades rechecks the effective policy under the tenant lock.
// Archived accounts retain their history and can no longer own a connection.
func EnforceDowngrades(ctx context.Context, db *pgxpool.Pool) error {
	apps, err := storage.New(db).ListApplications(ctx)
	if err != nil {
		return err
	}
	for _, app := range apps {
		var tenants []pgtype.UUID
		err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			q := storage.New(tx)
			if err := q.SetScope(ctx, app.String()); err != nil {
				return err
			}
			var err error
			tenants, err = q.ListDueDowngrades(ctx, app)
			return err
		})
		if err != nil {
			return err
		}
		for _, tenant := range tenants {
			err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
				q := storage.New(tx)
				if err := q.SetScope(ctx, app.String()); err != nil {
					return err
				}
				return enforce(ctx, q, app, tenant)
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func enforce(ctx context.Context, q *storage.Queries, app, tenant pgtype.UUID) error {
	if _, err := q.LockTenant(ctx, storage.LockTenantParams{ApplicationID: app, ID: tenant}); err != nil {
		return err
	}
	policy, err := q.EffectiveEntitlement(ctx, storage.EffectiveEntitlementParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return err
	}
	open, err := q.IsDowngradeOpen(ctx, storage.IsDowngradeOpenParams{ApplicationID: app, TenantID: tenant, Version: policy.Version})
	if err != nil {
		return err
	}
	if !policy.DowngradeDeadline.Valid || open {
		return nil
	}
	active, err := q.ListActiveAccounts(ctx, storage.ListActiveAccountsParams{ApplicationID: app, TenantID: tenant})
	if err != nil || len(active) <= int(policy.MaxAccounts) {
		return err
	}
	selected, err := q.ListSelectedAccounts(ctx, storage.ListSelectedAccountsParams{ApplicationID: app, TenantID: tenant, EntitlementVersion: policy.Version})
	if err != nil {
		return err
	}
	valid := make(map[pgtype.UUID]bool)
	for _, a := range active {
		valid[a.ID] = true
	}
	keep := make(map[pgtype.UUID]bool)
	var primary pgtype.UUID
	for _, id := range selected {
		if valid[id] && !keep[id] && len(keep) < int(policy.MaxAccounts) {
			keep[id] = true
			if !primary.Valid {
				primary = id
			}
		}
	}
	for _, a := range active {
		if len(keep) >= int(policy.MaxAccounts) {
			break
		}
		if !keep[a.ID] {
			keep[a.ID] = true
			if !primary.Valid {
				primary = a.ID
			}
		}
	}
	if err := q.ClearPrimary(ctx, storage.ClearPrimaryParams{ApplicationID: app, TenantID: tenant}); err != nil {
		return err
	}
	if err := q.SetPrimary(ctx, storage.SetPrimaryParams{ApplicationID: app, TenantID: tenant, ID: primary}); err != nil {
		return err
	}
	for _, a := range active {
		if keep[a.ID] {
			continue
		}
		n, err := q.ArchiveAccount(ctx, storage.ArchiveAccountParams{ApplicationID: app, TenantID: tenant, ID: a.ID})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrSelection
		}
		if err := q.InsertAccountEvent(ctx, storage.InsertAccountEventParams{ApplicationID: app, TenantID: tenant, AccountID: a.ID,
			EventType: "account.archived", ActorRef: "system:quota"}); err != nil {
			return err
		}
	}
	return nil
}
