package account_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/storage"
)

// The integration runner supplies a disposable database and two synthetic applications.
func TestReservationLifecycle(t *testing.T) {
	host := os.Getenv("OWAFS_TEST_DB_ADDRESS")
	if host == "" {
		t.Skip("isolated integration database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dsn := url.URL{Scheme: "postgres", Host: host, User: url.UserPassword("owafs_app", os.Getenv("OWAFS_APP_PASSWORD")), Path: "/owafs", RawQuery: "sslmode=disable"}
	db, err := pgxpool.New(ctx, dsn.String())
	if err != nil {
		t.Fatal("open database failed")
	}
	defer db.Close()
	var a, b pgtype.UUID
	if a.Scan(os.Getenv("OWAFS_TEST_APP_A")) != nil || b.Scan(os.Getenv("OWAFS_TEST_APP_B")) != nil {
		t.Fatal("invalid test application IDs")
	}
	scoped := func(app pgtype.UUID, fn func(*storage.Queries) error) error {
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			q := storage.New(tx)
			if err := q.SetScope(ctx, app.String()); err != nil {
				return err
			}
			return fn(q)
		})
	}
	tenant := func(app pgtype.UUID) pgtype.UUID {
		var id pgtype.UUID
		err := scoped(app, func(q *storage.Queries) error {
			row, err := q.UpsertTenant(ctx, storage.UpsertTenantParams{ApplicationID: app, ExternalID: "lifecycle-test", Name: "Lifecycle"})
			id = row.ID
			return err
		})
		if err != nil {
			t.Fatal("create tenant failed", err)
		}
		return id
	}
	ta, tb := tenant(a), tenant(b)
	reserve := func(app, tid pgtype.UUID, key, actor string) (account.Reservation, error) {
		hash := sha256.Sum256([]byte(key))
		var result account.Reservation
		err := scoped(app, func(q *storage.Queries) error {
			var err error
			result, err = account.Reserve(ctx, q, app, tid, hash[:], actor)
			return err
		})
		return result, err
	}
	first, err := reserve(a, ta, "first", "actor")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reserve(a, ta, "first", "actor")
	if err != nil || replay.ID != first.ID {
		t.Fatal("replay changed reservation", err)
	}
	if _, err = reserve(a, ta, "first", "other"); !errors.Is(err, account.ErrRequestConflict) {
		t.Fatal("actor conflict", err)
	}
	if _, err = reserve(a, ta, "second", "actor"); !errors.Is(err, account.ErrQuota) {
		t.Fatal("quota not enforced", err)
	}
	other, err := reserve(b, tb, "first", "actor")
	if err != nil {
		t.Fatal(err)
	}
	activate := func(app, tid, id pgtype.UUID, phone string) error {
		return scoped(app, func(q *storage.Queries) error { return account.ActivateVerified(ctx, q, app, tid, id, phone) })
	}
	if err = activate(a, ta, first.ID, "+12025550111"); err != nil {
		t.Fatal(err)
	}
	if err = activate(b, tb, other.ID, "+12025550111"); !errors.Is(err, account.ErrPhoneInUse) {
		t.Fatal("duplicate phone accepted", err)
	}
	if err = activate(b, tb, other.ID, "invalid"); !errors.Is(err, account.ErrPhone) {
		t.Fatal("invalid phone accepted", err)
	}
	if err = activate(b, tb, other.ID, "+12025550112"); err != nil {
		t.Fatal(err)
	}
	if _, err = reserve(a, ta, "third", "actor"); !errors.Is(err, account.ErrQuota) {
		t.Fatal("active slot not counted", err)
	}

	expired, err := reserve(a, tenantWithName(t, ctx, db, a), "expires", "actor")
	if err != nil {
		t.Fatal(err)
	}
	// Move only this synthetic reservation into the past.
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := storage.New(tx).SetScope(ctx, a.String()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE gateway.accounts SET reserved_until=clock_timestamp()-interval '1 second' WHERE id=$1 AND ownership_state='reserved'", expired.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = account.CleanupExpired(ctx, db); err != nil {
		t.Fatal(err)
	}
	var expiryTenant = expired.TenantID
	if _, err = reserve(a, expiryTenant, "expires", "actor"); !errors.Is(err, account.ErrExpired) {
		t.Fatal("expired key reused", err)
	}
	if err = activate(a, expiryTenant, expired.ID, "+12025550113"); !errors.Is(err, account.ErrExpired) {
		t.Fatal("expired activation accepted", err)
	}
	if _, err = reserve(a, expiryTenant, "new-key", "actor"); err != nil {
		t.Fatal("expired slot not released", err)
	}
}

func tenantWithName(t *testing.T, ctx context.Context, db *pgxpool.Pool, app pgtype.UUID) pgtype.UUID {
	t.Helper()
	var id pgtype.UUID
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := storage.New(tx)
		if err := q.SetScope(ctx, app.String()); err != nil {
			return err
		}
		row, err := q.UpsertTenant(ctx, storage.UpsertTenantParams{ApplicationID: app, ExternalID: "expiry-test", Name: "Expiry"})
		id = row.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}
