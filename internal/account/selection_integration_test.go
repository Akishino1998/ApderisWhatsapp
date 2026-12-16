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

func TestDowngradeArchivesUnselectedAccounts(t *testing.T) {
	host := os.Getenv("OWAFS_TEST_DB_ADDRESS")
	if host == "" {
		t.Skip("isolated integration database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dsn := url.URL{Scheme: "postgres", Host: host, User: url.UserPassword("owafs_app", os.Getenv("OWAFS_APP_PASSWORD")), Path: "/owafs", RawQuery: "sslmode=disable"}
	db, err := pgxpool.New(ctx, dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var app, tenant pgtype.UUID
	if app.Scan(os.Getenv("OWAFS_TEST_APP_A")) != nil {
		t.Fatal("invalid app")
	}
	scoped := func(fn func(pgx.Tx, *storage.Queries) error) error {
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			q := storage.New(tx)
			if err := q.SetScope(ctx, app.String()); err != nil {
				return err
			}
			return fn(tx, q)
		})
	}
	var ids []pgtype.UUID
	err = scoped(func(tx pgx.Tx, q *storage.Queries) error {
		row, err := q.UpsertTenant(ctx, storage.UpsertTenantParams{ApplicationID: app, ExternalID: "downgrade-test", Name: "Downgrade"})
		if err != nil {
			return err
		}
		tenant = row.ID
		_, err = tx.Exec(ctx, "INSERT INTO gateway.entitlements(application_id, tenant_id, version, max_accounts, effective_at) VALUES ($1,$2,1,3,now()-interval '6 days')", app, tenant)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, phone := range []string{"+12025550131", "+12025550132", "+12025550133"} {
		err = scoped(func(_ pgx.Tx, q *storage.Queries) error {
			hash := sha256.Sum256([]byte(phone))
			r, err := account.Reserve(ctx, q, app, tenant, hash[:], "owner")
			if err != nil {
				return err
			}
			ids = append(ids, r.ID)
			return account.ActivateVerified(ctx, q, app, tenant, r.ID, phone)
		})
		if err != nil {
			t.Fatalf("activate %d: %v", i, err)
		}
	}
	err = scoped(func(tx pgx.Tx, q *storage.Queries) error {
		_, err := tx.Exec(ctx, "INSERT INTO gateway.entitlements(application_id, tenant_id, version, max_accounts, effective_at, downgrade_deadline) VALUES ($1,$2,2,1,now()-interval '4 days',now()-interval '1 day')", app, tenant)
		if err != nil {
			return err
		}
		return q.InsertSelection(ctx, storage.InsertSelectionParams{ApplicationID: app, TenantID: tenant, EntitlementVersion: 2, AccountID: ids[2], Position: 0, SelectedBy: "owner"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = account.EnforceDowngrades(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err = account.EnforceDowngrades(ctx, db); err != nil {
		t.Fatal(err)
	}
	err = scoped(func(_ pgx.Tx, q *storage.Queries) error {
		active, err := q.ListActiveAccounts(ctx, storage.ListActiveAccountsParams{ApplicationID: app, TenantID: tenant})
		if err != nil {
			return err
		}
		if len(active) != 1 || active[0].ID != ids[2] || !active[0].IsPrimary {
			return errors.New("wrong retained account")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
