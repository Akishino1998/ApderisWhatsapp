package whatsapp

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var (
	ErrPairInput    = errors.New("invalid_pairing_request")
	ErrPairConflict = errors.New("pairing_conflict")
	ErrPairNotFound = errors.New("pairing_not_found")
	ErrPairBusy     = errors.New("pairing_unavailable")
)

type PairScope struct {
	App, Tenant, Account pgtype.UUID
	Actor                string
}

type PairOptions struct {
	Method string
	Phone  string
}

type PairStatus struct {
	ID            string     `json:"pairing_id"`
	ExpiresAt     time.Time  `json:"expires_at"`
	State         string     `json:"state"`
	QR            string     `json:"qr,omitempty"`
	Code          string     `json:"code,omitempty"`
	CodeExpiresAt *time.Time `json:"code_expires_at,omitempty"`
}

type pairEntry struct {
	scope    PairScope
	key      string
	options  PairOptions
	status   PairStatus
	terminal bool
}

type pairRunner func(context.Context, PairOptions, func(string, string, time.Duration)) (*store.Device, string, error)
type pairBinder func(context.Context, PairScope, *store.Device, string) error

type Pairings struct {
	mu      sync.Mutex
	entries map[string]*pairEntry
	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	run     pairRunner
	bind    pairBinder
}

func NewPairings(parent context.Context, sessions *Store, db *pgxpool.Pool) *Pairings {
	ctx, cancel := context.WithCancel(parent)
	p := &Pairings{entries: make(map[string]*pairEntry), ctx: ctx, cancel: cancel}
	p.run = func(ctx context.Context, opts PairOptions, publish func(string, string, time.Duration)) (*store.Device, string, error) {
		return sessions.runPairing(ctx, opts, publish)
	}
	p.bind = func(ctx context.Context, scope PairScope, device *store.Device, phone string) error {
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			q := storage.New(tx)
			if err := q.SetScope(ctx, scope.App.String()); err != nil {
				return err
			}
			reservation, err := q.GetPairableAccount(ctx, storage.GetPairableAccountParams{
				ApplicationID: scope.App, TenantID: scope.Tenant, ID: scope.Account,
			})
			if err != nil || (reservation.OwnershipState == "reserved" && reservation.ReservedBy != scope.Actor) {
				return ErrPairNotFound
			}
			if reservation.OwnershipState == "active" {
				if !reservation.PhoneE164.Valid || reservation.PhoneE164.String != phone || device == nil || device.ID == nil {
					return ErrPairConflict
				}
				saved, err := sessions.container.GetDevice(ctx, *device.ID)
				if err != nil || saved == nil {
					return ErrDevice
				}
				n, err := q.RelinkAccount(ctx, storage.RelinkAccountParams{ApplicationID: scope.App, TenantID: scope.Tenant, ID: scope.Account})
				if err != nil {
					return err
				}
				if n != 1 {
					return ErrPairConflict
				}
				return q.ReplaceSessionLink(ctx, storage.ReplaceSessionLinkParams{ApplicationID: scope.App, TenantID: scope.Tenant, AccountID: scope.Account, DeviceJid: device.ID.String()})
			}
			return sessions.BindVerified(ctx, q, scope.App, scope.Tenant, scope.Account, device, phone)
		})
	}
	return p
}

func sameAccount(a, b PairScope) bool {
	return a.App == b.App && a.Tenant == b.Tenant && a.Account == b.Account
}

// Start creates a short-lived pairing. The caller must first verify the reservation
// and the backend's authority to act for scope.Actor.
func (p *Pairings) Start(scope PairScope, key string, opts PairOptions, until time.Time) (PairStatus, error) {
	if key == "" || (opts.Method != "qr" && opts.Method != "code") ||
		(opts.Method == "qr" && opts.Phone != "") || (opts.Method == "code" && !phonePatternValid(opts.Phone)) {
		return PairStatus{}, ErrPairInput
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() != nil {
		return PairStatus{}, ErrPairBusy
	}
	now := time.Now().UTC()
	for id, e := range p.entries {
		if e.terminal && now.After(e.status.ExpiresAt.Add(5*time.Minute)) {
			delete(p.entries, id)
			continue
		}
		if !sameAccount(e.scope, scope) {
			continue
		}
		if e.key == key {
			if e.scope.Actor != scope.Actor || e.options != opts {
				return PairStatus{}, ErrPairConflict
			}
			return e.status, nil
		}
		if !e.terminal {
			return PairStatus{}, ErrPairConflict
		}
	}
	if len(p.entries) >= 1024 {
		return PairStatus{}, ErrPairBusy
	}
	deadline := now.Add(150 * time.Second)
	if until.Before(deadline) {
		deadline = until
	}
	if !deadline.After(now) {
		return PairStatus{}, ErrPairConflict
	}
	id := uuid.NewString()
	entry := &pairEntry{scope: scope, key: key, options: opts, status: PairStatus{ID: id, ExpiresAt: deadline, State: "pending"}}
	p.entries[id] = entry
	ctx, cancel := context.WithDeadline(p.ctx, deadline)
	p.workers.Add(1)
	go p.work(ctx, cancel, entry)
	return entry.status, nil
}

func phonePatternValid(phone string) bool {
	if len(phone) < 3 || len(phone) > 16 || phone[0] != '+' || phone[1] < '1' || phone[1] > '9' {
		return false
	}
	for _, c := range phone[2:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (p *Pairings) work(ctx context.Context, cancel context.CancelFunc, e *pairEntry) {
	defer p.workers.Done()
	defer cancel()
	publish := func(state, value string, ttl time.Duration) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if e.terminal || ctx.Err() != nil {
			return
		}
		e.status.State = state
		e.status.QR = ""
		e.status.Code = ""
		e.status.CodeExpiresAt = nil
		expiry := time.Now().UTC().Add(ttl)
		if ttl <= 0 || expiry.After(e.status.ExpiresAt) {
			expiry = e.status.ExpiresAt
		}
		e.status.CodeExpiresAt = &expiry
		if state == "qr" {
			e.status.QR = value
		} else if state == "code" {
			e.status.Code = value
		}
	}
	device, phone, err := p.run(ctx, e.options, publish)
	if err == nil && ctx.Err() == nil {
		err = p.bind(ctx, e.scope, device, phone)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	e.terminal = true
	e.status.QR = ""
	e.status.Code = ""
	e.status.CodeExpiresAt = nil
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		e.status.State = "expired"
	case err != nil || ctx.Err() != nil:
		e.status.State = "failed"
	default:
		e.status.State = "completed"
	}
}

func (p *Pairings) Get(scope PairScope, id string) (PairStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[id]
	if !ok || !sameAccount(e.scope, scope) || e.scope.Actor != scope.Actor ||
		time.Now().After(e.status.ExpiresAt.Add(5*time.Minute)) {
		return PairStatus{}, ErrPairNotFound
	}
	result := e.status
	if result.CodeExpiresAt != nil && !time.Now().Before(*result.CodeExpiresAt) {
		result.QR = ""
		result.Code = ""
		result.CodeExpiresAt = nil
		result.State = "pending"
	}
	return result, nil
}

func (p *Pairings) Close() {
	p.mu.Lock()
	p.cancel()
	p.mu.Unlock()
	p.workers.Wait()
}

func (s *Store) runPairing(ctx context.Context, opts PairOptions, publish func(string, string, time.Duration)) (*store.Device, string, error) {
	device := s.NewDevice()
	client := whatsmeow.NewClient(device, nil)
	client.EnableAutoReconnect = false
	qr, err := client.GetQRChannel(ctx)
	if err != nil {
		return nil, "", ErrPairBusy
	}
	defer client.Disconnect()
	if err = client.ConnectContext(ctx); err != nil {
		return nil, "", ErrPairBusy
	}
	codeSent := false
	for {
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case item, ok := <-qr:
			if !ok {
				return nil, "", ErrPairBusy
			}
			switch item.Event {
			case whatsmeow.QRChannelEventCode:
				if opts.Method == "qr" {
					publish("qr", item.Code, item.Timeout)
				} else if !codeSent {
					code, err := client.PairPhone(ctx, opts.Phone, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
					if err != nil {
						return nil, "", ErrPairBusy
					}
					codeSent = true
					publish("code", code, 0)
				}
			case whatsmeow.QRChannelSuccess.Event:
				if device.ID == nil || device.ID.Server != types.DefaultUserServer {
					return nil, "", ErrDevice
				}
				phone := "+" + device.ID.User
				if !phonePatternValid(phone) || (opts.Method == "code" && phone != opts.Phone) {
					return nil, "", ErrDevice
				}
				return device, phone, nil
			default:
				return nil, "", ErrPairBusy
			}
		}
	}
}
