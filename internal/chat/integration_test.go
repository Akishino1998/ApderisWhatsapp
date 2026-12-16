package chat_test

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/chat"
	"whatsapp.apderis.com/gateway/internal/httpapi"
	"whatsapp.apderis.com/gateway/internal/storage"
	"whatsapp.apderis.com/gateway/internal/webhook"
)

func sign(t *testing.T, private ed25519.PrivateKey, c access.Claims) string {
	t.Helper()
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"EdDSA","typ":"JWT"}`))
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	p := base64.RawURLEncoding.EncodeToString(data)
	sig := ed25519.Sign(private, []byte(h+"."+p))
	return h + "." + p + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestBrowserChatAndRevocation(t *testing.T) {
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
	var app, tenant, id pgtype.UUID
	if app.Scan(os.Getenv("OWAFS_TEST_APP_A")) != nil {
		t.Fatal("invalid app")
	}
	err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		q := storage.New(tx)
		r, err := q.UpsertTenant(ctx, storage.UpsertTenantParams{ApplicationID: app, ExternalID: "chat-test", Name: "Chat test"})
		if err != nil {
			return err
		}
		tenant = r.ID
		hash := sha256.Sum256([]byte("chat-test"))
		res, err := account.Reserve(ctx, q, app, tenant, hash[:], "owner")
		if err != nil {
			return err
		}
		id = res.ID
		return account.ActivateVerified(ctx, q, app, tenant, id, "+12025550141")
	})
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	origin := "https://app.example.test"
	if err = access.Configure(ctx, db, app, base64.StdEncoding.EncodeToString(pub), []string{origin}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	claims := access.Claims{Issuer: "owafs:" + app.String(), Audience: "owafs-whatsapp", App: app.String(), Tenant: tenant.String(), Account: id.String(), User: "staff", Version: 1, Permissions: []string{"whatsapp.view", "whatsapp.send"}, Issued: now, Expires: now + 300}
	token := sign(t, priv, claims)
	verified, err := access.Verify(ctx, db, token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = access.Verify(ctx, db, token+"x"); !errors.Is(err, access.ErrDenied) {
		t.Fatal("invalid signature accepted", err)
	}
	s := &chat.Store{DB: db}
	scope := chat.Scope{App: app, Tenant: tenant, Account: id}
	for _, group := range []bool{false, true} {
		jid := types.NewJID("12025550142", types.DefaultUserServer)
		if group {
			jid = types.NewJID("12345", types.GroupServer)
		}
		ev := &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: jid, Sender: jid, IsGroup: group}, ID: types.MessageID(jid.User), Timestamp: time.Now()}, Message: &waE2E.Message{Conversation: proto.String("hello")}}
		if err = s.Ingest(ctx, scope, ev); err != nil {
			t.Fatal(err)
		}
		if err = s.Ingest(ctx, scope, ev); err != nil {
			t.Fatal(err)
		}
	}
	convs, err := s.Conversations(ctx, verified)
	if err != nil || len(convs) != 1 || convs[0].Group {
		t.Fatal("group isolation", convs, err)
	}
	messages, err := s.History(ctx, verified, convs[0].ID, time.Time{})
	if err != nil || len(messages) != 1 {
		t.Fatal("deduplication", messages, err)
	}
	_, cursor, err := s.Changes(ctx, verified, "")
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := webhook.Configure(ctx, db, app, "http://127.0.0.1:1/webhook")
	if err != nil || endpoint == "" {
		t.Fatal("webhook configuration", err)
	}
	message, err := s.Queue(ctx, verified, convs[0].ID, "reply", "same-key")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.Queue(ctx, verified, convs[0].ID, "reply", "same-key")
	if err != nil || replay != message {
		t.Fatal("idempotency", err)
	}
	if _, err = s.Queue(ctx, verified, convs[0].ID, "different", "same-key"); !errors.Is(err, chat.ErrConflict) {
		t.Fatal("conflict", err)
	}
	changes, _, err := s.Changes(ctx, verified, cursor)
	if err != nil || len(changes) < 1 || changes[0].Type != "message.created" {
		t.Fatal("changes", changes, err)
	}
	var deliveries int
	if err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM gateway.webhook_deliveries WHERE application_id=$1 AND endpoint_id=$2 AND event_id=$3", app, endpoint, changes[0].ID).Scan(&deliveries)
	}); err != nil || deliveries != 1 {
		t.Fatal("missing transactional delivery", deliveries, err)
	}
	if _, err = webhook.Configure(ctx, db, app, ""); err != nil {
		t.Fatal(err)
	}
	ticket, err := access.Ticket(ctx, db, verified)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = access.Consume(ctx, db, ticket, "https://wrong.example"); !errors.Is(err, access.ErrDenied) {
		t.Fatal("origin accepted", err)
	}
	server := httptest.NewServer(httpapi.New(slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context) error { return nil }, db, nil))
	defer server.Close()
	conn, _, err := websocket.Dial(ctx, server.URL+"/v1/realtime", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{origin}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	frame, _ := json.Marshal(map[string]string{"ticket": ticket})
	if err = conn.Write(ctx, websocket.MessageText, frame); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.Read(ctx)
	if err != nil || string(data) != `{"type":"ready"}` {
		t.Fatal("realtime ready", string(data), err)
	}
	if _, err = access.Consume(ctx, db, ticket, origin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("ticket reused", err)
	}
	if err = access.Revoke(ctx, db, app, tenant, "staff", 2); err != nil {
		t.Fatal(err)
	}
	if _, err = access.Verify(ctx, db, token); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked token accepted", err)
	}
	readCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	for {
		if _, _, err = conn.Read(readCtx); err != nil {
			break
		}
	}
	if readCtx.Err() != nil {
		t.Fatal("revoked websocket remained open")
	}
	var keyHash []byte
	if err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT key_hash FROM gateway.applications WHERE id=$1", app).Scan(&keyHash)
	}); err != nil {
		t.Fatal(err)
	}
	var allowed atomic.Bool
	allowed.Store(true)
	callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, keyHash)
		_, _ = mac.Write([]byte(r.Header.Get("X-OWAFS-Timestamp") + "."))
		_, _ = mac.Write(body)
		if !hmac.Equal([]byte(r.Header.Get("X-OWAFS-Signature")), []byte("v1="+hex.EncodeToString(mac.Sum(nil)))) {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"allowed": allowed.Load()})
	}))
	defer callback.Close()
	if err = access.Configure(ctx, db, app, base64.StdEncoding.EncodeToString(pub), []string{origin}, callback.URL+"/introspect"); err != nil {
		t.Fatal(err)
	}
	claims.Version = 2
	token = sign(t, priv, claims)
	verified2, err := access.Verify(ctx, db, token)
	if err != nil {
		t.Fatal("callback denied valid token", err)
	}
	scheduled, err := s.Queue(ctx, verified2, convs[0].ID, "later", "schedule-key", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal("schedule", err)
	}
	if err = s.Cancel(ctx, verified2, scheduled); err != nil {
		t.Fatal("cancel schedule", err)
	}
	if err = s.Cancel(ctx, verified2, scheduled); err != nil {
		t.Fatal("repeat cancellation", err)
	}
	allowed.Store(false)
	if _, err = access.Verify(ctx, db, token); !errors.Is(err, access.ErrDenied) {
		t.Fatal("callback revocation ignored", err)
	}
}
