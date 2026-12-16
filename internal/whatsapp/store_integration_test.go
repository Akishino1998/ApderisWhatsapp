package whatsapp_test

import (
	"bytes"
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
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/types"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/storage"
	"whatsapp.apderis.com/gateway/internal/whatsapp"
)

func TestSessionPersistence(t *testing.T) {
	host := os.Getenv("OWAFS_TEST_DB_ADDRESS")
	if host == "" {
		t.Skip("isolated integration database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dsn := url.URL{Scheme: "postgres", Host: host, User: url.UserPassword("owafs_app", os.Getenv("OWAFS_APP_PASSWORD")), Path: "/owafs", RawQuery: "sslmode=disable"}
	db, err := pgxpool.New(ctx, dsn.String())
	if err != nil {
		t.Fatal("database unavailable")
	}
	defer db.Close()
	var a, b pgtype.UUID
	if a.Scan(os.Getenv("OWAFS_TEST_APP_A")) != nil || b.Scan(os.Getenv("OWAFS_TEST_APP_B")) != nil {
		t.Fatal("invalid application IDs")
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
	var tenant, accountID pgtype.UUID
	err = scoped(a, func(q *storage.Queries) error {
		row, err := q.UpsertTenant(ctx, storage.UpsertTenantParams{ApplicationID: a, ExternalID: "session-test", Name: "Session test"})
		if err != nil {
			return err
		}
		tenant = row.ID
		hash := sha256.Sum256([]byte("session-test-key"))
		reserved, err := account.Reserve(ctx, q, a, tenant, hash[:], "test")
		accountID = reserved.ID
		return err
	})
	if err != nil {
		t.Fatal("reservation failed", err)
	}
	sessions, err := whatsapp.Open(ctx, dsn.String())
	if err != nil {
		t.Fatal("open failed", err)
	}
	device := sessions.NewDevice()
	jid := types.NewJID("12025550121", types.DefaultUserServer)
	device.ID = &jid
	// Synthetic key material only. No network connection is opened.
	device.Account = &waAdv.ADVSignedDeviceIdentity{
		Details: []byte{1}, AccountSignature: make([]byte, 64),
		AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64),
	}
	if err = device.Save(ctx); err != nil {
		_ = sessions.Close()
		t.Fatal("save failed")
	}
	expected := append([]byte(nil), device.NoiseKey.Priv[:]...)
	err = scoped(a, func(q *storage.Queries) error {
		if err := sessions.BindVerified(ctx, q, a, tenant, accountID, device, "+12025550121"); err != nil {
			return err
		}
		// Never connect synthetic device keys to WhatsApp.
		_, err := q.SetConnectionState(ctx, storage.SetConnectionStateParams{
			ApplicationID: a, TenantID: tenant, ID: accountID, ConnectionState: "logged_out",
		})
		return err
	})
	if err != nil {
		_ = sessions.Close()
		t.Fatal("bind failed", err)
	}
	if err = sessions.Close(); err != nil {
		t.Fatal("close failed")
	}
	sessions, err = whatsapp.Open(ctx, dsn.String())
	if err != nil {
		t.Fatal("reopen failed", err)
	}
	defer sessions.Close()
	err = scoped(a, func(q *storage.Queries) error {
		client, err := sessions.LoadClient(ctx, q, a, tenant, accountID)
		if err != nil {
			return err
		}
		if !bytes.Equal(client.Store.NoiseKey.Priv[:], expected) {
			return errors.New("key mismatch")
		}
		if client.Store.GetJID() != jid {
			return errors.New("JID mismatch")
		}
		return nil
	})
	if err != nil {
		t.Fatal("reload failed", err)
	}
	err = scoped(b, func(q *storage.Queries) error {
		_, err := sessions.LoadClient(ctx, q, b, tenant, accountID)
		return err
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("cross-application session access accepted", err)
	}
}
