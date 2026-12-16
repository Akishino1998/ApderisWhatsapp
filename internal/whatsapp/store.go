package whatsapp

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var (
	ErrStore  = errors.New("whatsapp session store unavailable")
	ErrDevice = errors.New("whatsapp device is not saved")
)

type Store struct {
	container *sqlstore.Container
	db        *sql.DB
}

// Open upgrades the library-owned schema. The caller owns the returned store.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, ErrStore
	}
	cfg.RuntimeParams["search_path"] = "whatsmeow,pg_catalog"
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	container := sqlstore.NewWithDB(db, "postgres", nil)

	// Serialize library upgrades across gateway processes using the same database.
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, ErrStore
	}
	if _, err = conn.ExecContext(ctx, "SELECT pg_advisory_lock(741922603481)"); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, ErrStore
	}
	upgradeErr := container.Upgrade(ctx)
	unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	var unlocked bool
	unlockErr := conn.QueryRowContext(unlockCtx, "SELECT pg_advisory_unlock(741922603481)").Scan(&unlocked)
	cancel()
	_ = conn.Close()
	if upgradeErr != nil || unlockErr != nil || !unlocked {
		_ = container.Close()
		return nil, ErrStore
	}
	return &Store{container: container, db: db}, nil
}

func (s *Store) Close() error { return s.container.Close() }

// Check verifies access to the library schema without reading session keys.
func (s *Store) Check(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "SELECT 1 FROM whatsmeow_device LIMIT 0")
	if err != nil {
		return ErrStore
	}
	defer rows.Close()
	return rows.Err()
}

// NewDevice creates unsaved key material for a future pairing flow.
func (s *Store) NewDevice() *store.Device { return s.container.NewDevice() }

// BindVerified links a device saved by whatsmeow to its reservation.
// The caller must use a scoped transaction and roll it back on any error.
// verifiedPhone must come from the trusted pairing result.
func (s *Store) BindVerified(ctx context.Context, q *storage.Queries, app, tenant, id pgtype.UUID, device *store.Device, verifiedPhone string) error {
	if device == nil || device.ID == nil || device.ID.IsEmpty() {
		return ErrDevice
	}
	saved, err := s.container.GetDevice(ctx, *device.ID)
	if err != nil {
		return ErrStore
	}
	if saved == nil {
		return ErrDevice
	}
	if err := account.ActivateVerified(ctx, q, app, tenant, id, verifiedPhone); err != nil {
		return err
	}
	return q.InsertSessionLink(ctx, storage.InsertSessionLinkParams{
		ApplicationID: app, TenantID: tenant, AccountID: id, DeviceJid: device.ID.String(),
	})
}

// LoadClient only resolves devices through an active, application-scoped account.
func (s *Store) LoadClient(ctx context.Context, q *storage.Queries, app, tenant, id pgtype.UUID) (*whatsmeow.Client, error) {
	raw, err := q.GetSessionLink(ctx, storage.GetSessionLinkParams{ApplicationID: app, TenantID: tenant, AccountID: id})
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(raw)
	if err != nil {
		return nil, ErrDevice
	}
	device, err := s.container.GetDevice(ctx, jid)
	if err != nil {
		return nil, ErrStore
	}
	if device == nil {
		return nil, ErrDevice
	}
	return whatsmeow.NewClient(device, nil), nil
}
