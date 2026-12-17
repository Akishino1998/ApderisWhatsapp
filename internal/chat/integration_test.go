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
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mau.fi/whatsmeow/proto/waCommon"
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
	t.Setenv("OWAFS_CALLBACK_INTERNAL_HOSTS", "127.0.0.1:1")
	host := os.Getenv("OWAFS_TEST_DB_ADDRESS")
	if host == "" {
		t.Skip("isolated integration database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	s := &chat.Store{DB: db, MediaKey: make([]byte, 32)}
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
	jid := types.NewJID("12025550142", types.DefaultUserServer)
	source := types.MessageSource{Chat: jid, Sender: jid}
	original := &events.Message{Info: types.MessageInfo{MessageSource: source, ID: "12025550142", Timestamp: time.Now()}, Message: &waE2E.Message{Conversation: proto.String("hello")}}
	change := func(kind waE2E.ProtocolMessage_Type, id, text string) *events.Message {
		p := &waE2E.ProtocolMessage{Type: kind.Enum(), Key: &waCommon.MessageKey{ID: proto.String(id), RemoteJID: proto.String(jid.String())}}
		if kind == waE2E.ProtocolMessage_MESSAGE_EDIT {
			p.EditedMessage = &waE2E.Message{Conversation: proto.String(text)}
		}
		return &events.Message{Info: types.MessageInfo{MessageSource: source, Timestamp: time.Now()}, Message: &waE2E.Message{ProtocolMessage: p}}
	}
	if err = s.Ingest(ctx, scope, change(waE2E.ProtocolMessage_MESSAGE_EDIT, "12025550142", "edited secret")); err != nil {
		t.Fatal(err)
	}
	if found, err := s.Search(ctx, verified, "edited secret"); err != nil || len(found) != 1 {
		t.Fatal("edit not searchable", found, err)
	}
	if err = s.Ingest(ctx, scope, change(waE2E.ProtocolMessage_REVOKE, "12025550142", "")); err != nil {
		t.Fatal(err)
	}
	if err = s.Ingest(ctx, scope, original); err != nil {
		t.Fatal(err)
	}
	if found, err := s.Search(ctx, verified, "edited secret"); err != nil || len(found) != 0 {
		t.Fatal("revoked content retained", found, err)
	}
	if found, err := s.Search(ctx, verified, "hello"); err != nil || len(found) != 0 {
		t.Fatal("replayed content restored", found, err)
	}
	restricted := &events.Message{Info: types.MessageInfo{MessageSource: source, ID: "restricted", Timestamp: time.Now()}, IsViewOnce: true, Message: &waE2E.Message{Conversation: proto.String("private secret")}}
	if err = s.Ingest(ctx, scope, restricted); err != nil {
		t.Fatal(err)
	}
	if found, err := s.Search(ctx, verified, "private secret"); err != nil || len(found) != 0 {
		t.Fatal("restricted content indexed", found, err)
	}
	history, err := s.History(ctx, verified, convs[0].ID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var restrictedID string
	for _, m := range history {
		if m.Kind == "view_once" {
			restrictedID = m.ID
		}
	}
	if restrictedID == "" {
		t.Fatal("missing restricted marker")
	}
	for i := 0; i < 2; i++ {
		if err = s.Viewed(ctx, verified, convs[0].ID, []string{restrictedID}); err != nil {
			t.Fatal(err)
		}
	}
	var views, reads int
	if err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM gateway.message_views WHERE application_id=$1 AND message_id=$2", app, restrictedID).Scan(&views); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT count(*) FROM gateway.read_jobs WHERE application_id=$1 AND message_id=$2", app, restrictedID).Scan(&reads)
	}); err != nil || views != 1 || reads != 0 {
		t.Fatal("restricted read receipt", views, reads, err)
	}
	media := &events.Message{Info: types.MessageInfo{MessageSource: source, ID: "media-test", Timestamp: time.Now()},
		Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{DirectPath: proto.String("/media/test"), MediaKey: make([]byte, 32), FileSHA256: make([]byte, 32), FileEncSHA256: make([]byte, 32), FileLength: proto.Uint64(5)}}}
	if err = s.Ingest(ctx, scope, media); err != nil {
		t.Fatal(err)
	}
	history, err = s.History(ctx, verified, convs[0].ID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var mediaID string
	for _, m := range history {
		if m.Kind == "image" {
			mediaID = m.ID
		}
	}
	if mediaID == "" {
		t.Fatal("missing media marker")
	}
	if _, err = s.Media(ctx, verified, mediaID); err != nil {
		t.Fatal("media descriptor", err)
	}
	s.MediaDir = t.TempDir()
	if err = s.CacheMedia(ctx, scope, mediaID, []byte("media")); err == nil {
		t.Fatal("unconfigured media quota allowed persistence")
	}
	if err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO gateway.entitlements(application_id,tenant_id,version,max_accounts,media_bytes,effective_at) VALUES($1,$2,1,1,5,clock_timestamp())", app, tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.CacheMedia(ctx, scope, mediaID, []byte("media")); err != nil {
		t.Fatal("cache media", err)
	}
	if data, err := s.CachedMedia(ctx, scope, mediaID); err != nil || string(data) != "media" {
		t.Fatal("cached media", err)
	}
	if err = s.CacheMedia(ctx, scope, mediaID, []byte("other")); err == nil {
		t.Fatal("duplicate cache allowed")
	}
	media.Info.ID = "view-once-flag"
	media.Message.ImageMessage.ViewOnce = proto.Bool(true)
	if err = s.Ingest(ctx, scope, media); err != nil {
		t.Fatal(err)
	}
	history, err = s.History(ctx, verified, convs[0].ID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range history {
		if m.Kind == "view_once" {
			if _, err = s.Media(ctx, verified, m.ID); !errors.Is(err, chat.ErrMediaUnavailable) {
				t.Fatal("restricted descriptor exposed", err)
			}
		}
	}
	if err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO gateway.entitlements(application_id,tenant_id,version,max_accounts,media_bytes,message_days,media_days,effective_at) VALUES($1,$2,2,1,0,1,1,clock_timestamp())", app, tenant); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE gateway.messages SET business_at=clock_timestamp()-interval '2 days' WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4", app, tenant, id, mediaID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.SweepRetention(ctx, app); err != nil {
		t.Fatal("retention", err)
	}
	if _, err = s.Media(ctx, verified, mediaID); !errors.Is(err, chat.ErrMediaUnavailable) {
		t.Fatal("expired media available", err)
	}
	if err = s.SweepMediaCache(ctx, app); err != nil {
		t.Fatal("media cache sweep", err)
	}
	if files, err := os.ReadDir(s.MediaDir); err != nil || len(files) != 0 {
		t.Fatal("expired media file retained", err)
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
	for _, tc := range []struct {
		site string
		code int
	}{{"same-origin", http.StatusOK}, {"cross-site", http.StatusForbidden}} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v1/accounts/"+id.String()+"/conversations", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", server.URL)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.code {
			t.Fatalf("origin %s: got %d, want %d", tc.site, res.StatusCode, tc.code)
		}
	}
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
	callbackURL, err := url.Parse(callback.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OWAFS_CALLBACK_INTERNAL_HOSTS", "127.0.0.1:1,"+callbackURL.Host)
	if err = access.Configure(ctx, db, app, base64.StdEncoding.EncodeToString(pub), []string{origin}, callback.URL+"/introspect"); err != nil {
		t.Fatal(err)
	}
	claims.Version = 2
	token = sign(t, priv, claims)
	verified2, err := access.Verify(ctx, db, token)
	if err != nil {
		t.Fatal("callback denied valid token", err)
	}
	if err = chat.ConfigureDispatch(ctx, db, app, callback.URL+"/dispatch"); err != nil {
		t.Fatal(err)
	}
	dispatch := chat.Dispatch{Ref: uuid.NewString(), Recipient: "+12025550143", Text: "invoice notice", Category: "invoice"}
	dispatchID, err := s.QueueDispatch(ctx, scope, dispatch)
	if err != nil {
		t.Fatal("queue dispatch", err)
	}
	if replay, err := s.QueueDispatch(ctx, scope, dispatch); err != nil || replay != dispatchID {
		t.Fatal("dispatch idempotency", err)
	}
	changed := dispatch
	changed.Text = "different"
	if _, err = s.QueueDispatch(ctx, scope, changed); !errors.Is(err, chat.ErrConflict) {
		t.Fatal("dispatch conflict", err)
	}
	dispatchJob := chat.Job{Scope: scope, DispatchRef: dispatch.Ref, Category: dispatch.Category, JID: "12025550143@s.whatsapp.net", Body: dispatch.Text}
	if err = chat.AuthorizeDispatch(ctx, db, dispatchJob); err != nil {
		t.Fatal("dispatch authorization", err)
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
	if err = chat.AuthorizeDispatch(ctx, db, dispatchJob); !errors.Is(err, access.ErrDenied) {
		t.Fatal("dispatch revocation ignored", err)
	}
	if _, err = access.Verify(ctx, db, token); !errors.Is(err, access.ErrDenied) {
		t.Fatal("callback revocation ignored", err)
	}
	allowed.Store(true)
	ticket, err = access.Ticket(ctx, db, verified2)
	if err != nil {
		t.Fatal(err)
	}
	live, _, err := websocket.Dial(ctx, server.URL+"/v1/realtime", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{origin}}})
	if err != nil {
		t.Fatal(err)
	}
	defer live.CloseNow()
	frame, _ = json.Marshal(map[string]string{"ticket": ticket})
	if err = live.Write(ctx, websocket.MessageText, frame); err != nil {
		t.Fatal(err)
	}
	if _, _, err = live.Read(ctx); err != nil {
		t.Fatal(err)
	}
	allowed.Store(false)
	recheck, stopRecheck := context.WithTimeout(ctx, 9*time.Second)
	defer stopRecheck()
	for {
		if _, _, err = live.Read(recheck); err != nil {
			break
		}
	}
	if recheck.Err() != nil {
		t.Fatal("live socket retained revoked access")
	}
	allowed.Store(true)
	replyEvent := &events.Message{Info: types.MessageInfo{MessageSource: source, ID: "reply-target", Timestamp: time.Now()},
		Message: &waE2E.Message{Conversation: proto.String("quoted text")}}
	if err = s.Ingest(ctx, scope, replyEvent); err != nil {
		t.Fatal(err)
	}
	history, err = s.History(ctx, verified2, convs[0].ID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var target string
	for _, m := range history {
		if m.Body == "quoted text" {
			target = m.ID
		}
	}
	if target == "" {
		t.Fatal("reply target missing")
	}
	replyID, err := s.QueueReply(ctx, verified2, convs[0].ID, "reply", "reply-key", target)
	if err != nil {
		t.Fatal("queue reply", err)
	}
	if replay, err := s.QueueReply(ctx, verified2, convs[0].ID, "reply", "reply-key", target); err != nil || replay != replyID {
		t.Fatal("reply idempotency", err)
	}
	history, err = s.History(ctx, verified2, convs[0].ID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range history {
		if m.ID == replyID && m.ReplyTo != nil && *m.ReplyTo == target {
			found = true
		}
	}
	if !found {
		t.Fatal("reply reference missing")
	}
	if err = s.Ingest(ctx, scope, change(waE2E.ProtocolMessage_REVOKE, "reply-target", "")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.QueueReply(ctx, verified2, convs[0].ID, "another", "reply-key-2", target); !errors.Is(err, chat.ErrNotFound) {
		t.Fatal("revoked reply target accepted", err)
	}
	var own string
	if err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO gateway.messages(application_id,tenant_id,account_id,conversation_id,wa_id,
			sender_ref,direction,source,actor_ref,body,business_at,status,sent_at)
			VALUES($1,$2,$3,$4,'action-target','self','outbound','apderis','staff','old',clock_timestamp(),'sent',clock_timestamp())
			RETURNING id::text`, app, tenant, id, convs[0].ID).Scan(&own)
	}); err != nil {
		t.Fatal(err)
	}
	edit, err := s.QueueAction(ctx, verified2, own, "edit", "new", "edit-key")
	if err != nil {
		t.Fatal("queue edit", err)
	}
	if replay, err := s.QueueAction(ctx, verified2, own, "edit", "new", "edit-key"); err != nil || replay != edit {
		t.Fatal("action idempotency", err)
	}
	if _, err = s.QueueAction(ctx, verified2, own, "edit", "different", "edit-key"); !errors.Is(err, chat.ErrConflict) {
		t.Fatal("action conflict", err)
	}
	if _, err = s.QueueAction(ctx, verified2, target, "revoke", "", "bad-key"); err == nil {
		t.Fatal("revoked target accepted")
	}
	actionCtx, stopActions := context.WithTimeout(ctx, 20*time.Second)
	doneActions := make(chan struct{})
	defer func() { stopActions(); <-doneActions }()
	go func() {
		defer close(doneActions)
		s.RunActions(actionCtx, func(_ context.Context, a chat.Action) (bool, error) {
			return true, nil
		}, func(code string) { t.Error(code) })
	}()
	for actionCtx.Err() == nil {
		state, e := s.ActionStatus(ctx, verified2, edit)
		if e != nil {
			t.Fatal(e)
		}
		if state == "sent" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	updated, err := s.Message(ctx, verified2, own)
	if err != nil || updated.Body != "new" {
		t.Fatal("edit not applied", err)
	}
	reaction, err := s.QueueAction(ctx, verified2, own, "reaction", "👍", "reaction-key")
	if err != nil {
		t.Fatal("queue reaction", err)
	}
	for actionCtx.Err() == nil {
		state, e := s.ActionStatus(ctx, verified2, reaction)
		if e != nil {
			t.Fatal(e)
		}
		if state == "sent" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	revoke, err := s.QueueAction(ctx, verified2, own, "revoke", "", "revoke-key")
	if err != nil {
		t.Fatal("queue revoke", err)
	}
	for actionCtx.Err() == nil {
		state, e := s.ActionStatus(ctx, verified2, revoke)
		if e != nil {
			t.Fatal(e)
		}
		if state == "sent" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	stopActions()
	<-doneActions
	reactionState, _ := s.ActionStatus(ctx, verified2, reaction)
	revokeState, _ := s.ActionStatus(ctx, verified2, revoke)
	if reactionState != "sent" || revokeState != "sent" {
		var diagnostic string
		_ = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT string_agg(kind || ':' || status || ':' ||
				(available_at-clock_timestamp())::text || ':' || coalesce(started_at::text,'none'), ',')
				FROM gateway.message_actions WHERE application_id=$1 AND account_id=$2`, app, id).Scan(&diagnostic)
		})
		t.Fatalf("action states: reaction=%s revoke=%s rows=%s", reactionState, revokeState, diagnostic)
	}
	state, err := s.ActionStatus(ctx, verified2, edit)
	if err != nil || state != "sent" {
		t.Fatal("action not sent", state, err)
	}
	updated, err = s.Message(ctx, verified2, own)
	if err != nil || updated.Kind != "revoked" || updated.Body != "" {
		t.Fatal("revoke not applied", updated.Kind, updated.Body, err)
	}
	var destination, forwardOriginal string
	err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO gateway.conversations(application_id,tenant_id,account_id,chat_jid,is_group,last_message_at)
			VALUES($1,$2,$3,'12025550198@s.whatsapp.net',false,clock_timestamp()) RETURNING id::text`,
			app, tenant, id).Scan(&destination); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO gateway.messages(application_id,tenant_id,account_id,conversation_id,
			wa_id,sender_ref,direction,source,body,business_at,status)
			VALUES($1,$2,$3,$4,'forward-source','customer','inbound','whatsapp','forward text',clock_timestamp(),'received')
			RETURNING id::text`, app, tenant, id, convs[0].ID).Scan(&forwardOriginal)
	})
	if err != nil {
		t.Fatal(err)
	}
	forward, err := s.QueueForward(ctx, verified2, destination, forwardOriginal, "forward-key")
	if err != nil {
		t.Fatal("queue forward", err)
	}
	if replay, err := s.QueueForward(ctx, verified2, destination, forwardOriginal, "forward-key"); err != nil || replay != forward {
		t.Fatal("forward idempotency", err)
	}
	if _, err := s.QueueForward(ctx, verified2, destination, own, "revoked-forward"); !errors.Is(err, chat.ErrNotFound) {
		t.Fatal("revoked forward accepted", err)
	}
	forwardChanged, err := s.QueueForward(ctx, verified2, destination, forwardOriginal, "changed-forward")
	if err != nil {
		t.Fatal(err)
	}
	// A changed source must invalidate its queued forward.
	err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE gateway.messages SET revision=revision+1 WHERE application_id=$1 AND id=$2`, app, forwardOriginal)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := s.QueueForward(ctx, verified2, destination, forwardOriginal, "fresh-forward")
	if err != nil {
		t.Fatal(err)
	}
	forwardCtx, stopForward := context.WithTimeout(ctx, 20*time.Second)
	doneForward := make(chan struct{})
	defer func() { stopForward(); <-doneForward }()
	go func() {
		defer close(doneForward)
		s.Run(forwardCtx, func(_ context.Context, j chat.Job) (bool, error) {
			if j.ID == fresh && (j.ForwardFrom != forwardOriginal || j.Body != "forward text") {
				t.Error("forward payload mismatch")
			}
			if j.ID == fresh {
				echo := &events.Message{Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: types.NewJID("12025550198", types.DefaultUserServer), Sender: jid, IsFromMe: true},
					ID:            types.MessageID(j.WAID), Timestamp: time.Now(),
				}, Message: &waE2E.Message{Conversation: proto.String(j.Body)}}
				if err := s.Ingest(forwardCtx, scope, echo); err != nil {
					t.Error("forward echo", err)
					return true, err
				}
			}
			return true, nil
		}, func(code string) { t.Error(code) })
	}()
	for forwardCtx.Err() == nil {
		a, e := s.Message(ctx, verified2, fresh)
		b, f := s.Message(ctx, verified2, forwardChanged)
		if e != nil || f != nil {
			t.Fatal(e, f)
		}
		if a.Status == "sent" && b.Status == "cancelled" {
			if a.Body != "forward text" || b.Body != "" {
				t.Fatal("forward persistence mismatch")
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("forward processing timed out")
}
