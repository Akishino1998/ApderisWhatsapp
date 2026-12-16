package whatsapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"go.mau.fi/whatsmeow/store"
)

func testID(n byte) pgtype.UUID {
	var b [16]byte
	b[15] = n
	return pgtype.UUID{Bytes: b, Valid: true}
}

func TestPairingLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pairings{entries: make(map[string]*pairEntry), ctx: ctx, cancel: cancel}
	defer p.Close()
	published := make(chan struct{})
	finish := make(chan struct{})
	p.run = func(ctx context.Context, _ PairOptions, publish func(string, string, time.Duration)) (*store.Device, string, error) {
		publish("qr", "synthetic-qr", time.Minute)
		close(published)
		select {
		case <-finish:
			return &store.Device{}, "+12025550123", nil
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	bound := make(chan string, 1)
	p.bind = func(_ context.Context, _ PairScope, _ *store.Device, phone string) error { bound <- phone; return nil }
	scope := PairScope{App: testID(1), Tenant: testID(2), Account: testID(3), Actor: "owner"}
	first, err := p.Start(scope, "key", PairOptions{Method: "qr"}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	<-published
	status, err := p.Get(scope, first.ID)
	if err != nil || status.QR != "synthetic-qr" || status.State != "qr" {
		t.Fatal("QR unavailable", err)
	}
	replay, err := p.Start(scope, "key", PairOptions{Method: "qr"}, time.Now().Add(time.Minute))
	if err != nil || replay.ID != first.ID {
		t.Fatal("replay changed", err)
	}
	if _, err = p.Start(scope, "other", PairOptions{Method: "qr"}, time.Now().Add(time.Minute)); !errors.Is(err, ErrPairConflict) {
		t.Fatal("parallel pairing accepted", err)
	}
	wrong := scope
	wrong.Actor = "other"
	if _, err = p.Get(wrong, first.ID); !errors.Is(err, ErrPairNotFound) {
		t.Fatal("actor isolation failed", err)
	}
	wrong = scope
	wrong.App = testID(4)
	if _, err = p.Get(wrong, first.ID); !errors.Is(err, ErrPairNotFound) {
		t.Fatal("application isolation failed", err)
	}
	close(finish)
	select {
	case phone := <-bound:
		if phone != "+12025550123" {
			t.Fatal("wrong verified number")
		}
	case <-time.After(time.Second):
		t.Fatal("binding did not run")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		status, err = p.Get(scope, first.ID)
		if err == nil && status.State == "completed" {
			if status.QR != "" || status.Code != "" {
				t.Fatal("secret retained")
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("pairing did not complete")
}

func TestPairingExpiryAndValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pairings{entries: make(map[string]*pairEntry), ctx: ctx, cancel: cancel}
	defer p.Close()
	p.run = func(ctx context.Context, _ PairOptions, _ func(string, string, time.Duration)) (*store.Device, string, error) {
		<-ctx.Done()
		return nil, "", ctx.Err()
	}
	scope := PairScope{App: testID(1), Tenant: testID(2), Account: testID(3), Actor: "owner"}
	for _, options := range []PairOptions{{Method: "code"}, {Method: "qr", Phone: "+12025550123"}, {Method: "unknown"}} {
		if _, err := p.Start(scope, "key", options, time.Now().Add(time.Minute)); !errors.Is(err, ErrPairInput) {
			t.Fatal("invalid options accepted")
		}
	}
	status, err := p.Start(scope, "key", PairOptions{Method: "code", Phone: "+12025550123"}, time.Now().Add(30*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		value, err := p.Get(scope, status.ID)
		if err == nil && value.State == "expired" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("pairing did not expire")
}
