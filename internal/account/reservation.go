package account

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var (
	ErrQuota           = errors.New("account_quota_exceeded")
	ErrRequestConflict = errors.New("reservation_key_conflict")
	ErrExpired         = errors.New("reservation_expired")
	ErrPhoneInUse      = errors.New("phone_already_bound")
	ErrPhone           = errors.New("invalid_verified_phone")
	phonePattern       = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
)

type Reservation struct {
	ID       pgtype.UUID
	TenantID pgtype.UUID
	State    string
	Until    time.Time
}

// Reserve runs inside the caller's application-scoped transaction.
// All operations that change slots or entitlements lock the same tenant row.
func Reserve(ctx context.Context, q *storage.Queries, app, tenant pgtype.UUID, keyHash []byte, requestedBy string) (Reservation, error) {
	if _, err := q.LockTenant(ctx, storage.LockTenantParams{ApplicationID: app, ID: tenant}); err != nil {
		return Reservation{}, err
	}
	scope := storage.DeleteExpiredReservationsParams{ApplicationID: app, TenantID: tenant}
	if err := q.DeleteExpiredReservations(ctx, scope); err != nil {
		return Reservation{}, err
	}
	previous, err := q.GetReservationRequest(ctx, storage.GetReservationRequestParams{ApplicationID: app, TenantID: tenant, KeyHash: keyHash})
	if err == nil {
		if previous.RequestedBy != requestedBy {
			return Reservation{}, ErrRequestConflict
		}
		if !previous.AccountID.Valid {
			return Reservation{}, ErrExpired
		}
		row, err := q.GetAccount(ctx, storage.GetAccountParams{ApplicationID: app, TenantID: tenant, ID: previous.AccountID})
		if err != nil {
			return Reservation{}, err
		}
		if row.OwnershipState != "reserved" {
			return Reservation{}, ErrRequestConflict
		}
		return Reservation{row.ID, row.TenantID, row.OwnershipState, row.ReservedUntil.Time}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Reservation{}, err
	}
	policy, err := q.EffectiveEntitlement(ctx, storage.EffectiveEntitlementParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return Reservation{}, err
	}
	occupied, err := q.CountOccupiedSlots(ctx, storage.CountOccupiedSlotsParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return Reservation{}, err
	}
	if occupied >= int64(policy.MaxAccounts) {
		return Reservation{}, ErrQuota
	}
	row, err := q.InsertReservation(ctx, storage.InsertReservationParams{ApplicationID: app, TenantID: tenant, ReservedBy: requestedBy})
	if err != nil {
		return Reservation{}, err
	}
	err = q.InsertReservationRequest(ctx, storage.InsertReservationRequestParams{
		ApplicationID: app, TenantID: tenant, KeyHash: keyHash, RequestedBy: requestedBy, AccountID: row.ID,
	})
	if err != nil {
		return Reservation{}, err
	}
	return Reservation{row.ID, row.TenantID, row.OwnershipState, row.ReservedUntil.Time}, nil
}

// ActivateVerified is for the trusted WhatsApp adapter after it verifies the number.
// The caller must roll back the transaction on error.
func ActivateVerified(ctx context.Context, q *storage.Queries, app, tenant, id pgtype.UUID, verifiedPhone string) error {
	if !phonePattern.MatchString(verifiedPhone) {
		return ErrPhone
	}
	if _, err := q.LockTenant(ctx, storage.LockTenantParams{ApplicationID: app, ID: tenant}); err != nil {
		return err
	}
	policy, err := q.EffectiveEntitlement(ctx, storage.EffectiveEntitlementParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return err
	}
	occupied, err := q.CountOccupiedSlots(ctx, storage.CountOccupiedSlotsParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return err
	}
	if occupied > int64(policy.MaxAccounts) {
		return ErrQuota
	}
	_, err = q.ActivateReservation(ctx, storage.ActivateReservationParams{
		ApplicationID: app, TenantID: tenant, ID: id, PhoneE164: pgtype.Text{String: verifiedPhone, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrExpired
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "accounts_bound_phone" {
		return ErrPhoneInUse
	}
	return err
}

// CleanupExpired uses the same tenant lock as reservation and activation.
func CleanupExpired(ctx context.Context, db *pgxpool.Pool) error {
	q := storage.New(db)
	apps, err := q.ListApplications(ctx)
	if err != nil {
		return err
	}
	for _, app := range apps {
		var tenants []pgtype.UUID
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			scoped := storage.New(tx)
			if err := scoped.SetScope(ctx, app.String()); err != nil {
				return err
			}
			var err error
			tenants, err = scoped.ListExpiredTenants(ctx, app)
			return err
		})
		if err != nil {
			return err
		}
		for _, tenant := range tenants {
			err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
				scoped := storage.New(tx)
				if err := scoped.SetScope(ctx, app.String()); err != nil {
					return err
				}
				if _, err := scoped.LockTenant(ctx, storage.LockTenantParams{ApplicationID: app, ID: tenant}); err != nil {
					return err
				}
				return scoped.DeleteExpiredReservations(ctx, storage.DeleteExpiredReservationsParams{ApplicationID: app, TenantID: tenant})
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}
