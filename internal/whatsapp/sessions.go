package whatsapp

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"whatsapp.apderis.com/gateway/internal/storage"
)

const sessionOwnerLock int64 = 741922603482

type SessionScope struct{ App, Tenant, Account pgtype.UUID }
type sessionWorker struct {
	cancel    context.CancelFunc
	done      chan struct{}
	commands  chan logoutCommand
	sends     chan sendCommand
	reads     chan readCommand
	downloads chan downloadCommand
}

type readCommand struct {
	ctx              context.Context
	chat, sender, id string
	result           chan error
}

type sendCommand struct {
	ctx           context.Context
	jid, id, body string
	reply         *ReplyTarget
	forward       bool
	action        *MessageAction
	result        chan sendResult
}
type ReplyTarget struct {
	ID, Sender, Text string
}
type MessageAction struct {
	Kind, TargetID, Sender, Body string
}
type sendResult struct {
	at        time.Time
	attempted bool
	err       error
}
type logoutCommand struct {
	ctx    context.Context
	result chan error
}

var ErrSessionUnavailable = errors.New("session_unavailable")

// Sessions owns the WhatsApp connections in one gateway process. A database
// advisory lock prevents two processes from opening the same devices.
type Sessions struct {
	ctx        context.Context
	cancel     context.CancelFunc
	db         *pgxpool.Pool
	store      *Store
	log        *slog.Logger
	owner      *pgxpool.Conn
	workers    map[SessionScope]*sessionWorker
	controls   sync.Map
	done       chan struct{}
	ready      atomic.Bool
	once       sync.Once
	onMessage  func(SessionScope, *events.Message)
	onReceipt  func(SessionScope, *events.Receipt)
	mediaSlots chan struct{}
}

type Handlers struct {
	Message func(SessionScope, *events.Message)
	Receipt func(SessionScope, *events.Receipt)
}

func StartSessions(parent context.Context, db *pgxpool.Pool, store *Store, log *slog.Logger, handlers ...Handlers) (*Sessions, error) {
	owner, err := db.Acquire(parent)
	if err != nil {
		return nil, err
	}
	var locked bool
	if err = owner.QueryRow(parent, "SELECT pg_try_advisory_lock($1)", sessionOwnerLock).Scan(&locked); err != nil || !locked {
		owner.Release()
		return nil, errors.New("whatsapp session owner unavailable")
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Sessions{ctx: ctx, cancel: cancel, db: db, store: store, log: log, owner: owner,
		workers: make(map[SessionScope]*sessionWorker), done: make(chan struct{}), mediaSlots: make(chan struct{}, 4)}
	s.ready.Store(true)
	if len(handlers) > 0 {
		s.onMessage = handlers[0].Message
		s.onReceipt = handlers[0].Receipt
	}
	go s.run()
	return s, nil
}

// Ready reports whether this process currently owns session management.
func (s *Sessions) Ready() bool { return s.ready.Load() }

func (s *Sessions) stopWorkers() {
	for _, w := range s.workers {
		w.cancel()
	}
	for scope, w := range s.workers {
		<-w.done
		delete(s.workers, scope)
		s.controls.Delete(scope)
	}
}

func (s *Sessions) releaseOwner() {
	if s.owner == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var unlocked bool
	if err := s.owner.QueryRow(ctx, "SELECT pg_advisory_unlock($1)", sessionOwnerLock).Scan(&unlocked); err != nil || !unlocked {
		conn := s.owner.Hijack()
		_ = conn.Close(ctx)
	} else {
		s.owner.Release()
	}
	s.owner = nil
}

func (s *Sessions) acquireOwner() bool {
	ctx, cancel := context.WithTimeout(s.ctx, 4*time.Second)
	defer cancel()
	owner, err := s.db.Acquire(ctx)
	if err != nil {
		return false
	}
	var locked bool
	if err = owner.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", sessionOwnerLock).Scan(&locked); err != nil || !locked {
		owner.Release()
		return false
	}
	s.owner = owner
	return true
}

func (s *Sessions) run() {
	defer close(s.done)
	defer func() {
		s.ready.Store(false)
		s.stopWorkers()
		s.releaseOwner()
	}()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if s.owner == nil && !s.acquireOwner() {
			if !waitSession(s.ctx, 5*time.Second) {
				return
			}
			continue
		}
		check, cancel := context.WithTimeout(s.ctx, 4*time.Second)
		err := s.owner.Ping(check)
		cancel()
		if err != nil {
			s.ready.Store(false)
			s.stopWorkers()
			s.releaseOwner()
			if s.ctx.Err() != nil {
				return
			}
			s.log.Warn("session_ownership_lost")
			continue
		}
		check, cancel = context.WithTimeout(s.ctx, 15*time.Second)
		accounts, err := s.list(check)
		cancel()
		if err != nil {
			// Stop connections when account state cannot be verified.
			s.log.Warn("session_reconcile_failed")
			accounts = nil
		}
		s.ready.Store(err == nil)
		desired := make(map[SessionScope]bool, len(accounts))
		for _, scope := range accounts {
			desired[scope] = true
		}
		for scope, w := range s.workers {
			if !desired[scope] {
				w.cancel()
				<-w.done
				delete(s.workers, scope)
				s.controls.Delete(scope)
			} else {
				select {
				case <-w.done:
					delete(s.workers, scope)
					s.controls.Delete(scope)
				default:
				}
			}
		}
		for scope := range desired {
			if _, ok := s.workers[scope]; ok {
				continue
			}
			ctx, cancel := context.WithCancel(s.ctx)
			w := &sessionWorker{cancel: cancel, done: make(chan struct{}), commands: make(chan logoutCommand), sends: make(chan sendCommand), reads: make(chan readCommand), downloads: make(chan downloadCommand)}
			s.workers[scope] = w
			s.controls.Store(scope, w)
			go func(scope SessionScope, w *sessionWorker) {
				defer close(w.done)
				defer w.cancel()
				s.work(ctx, scope, w)
			}(scope, w)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Sessions) list(ctx context.Context) ([]SessionScope, error) {
	apps, err := storage.New(s.db).ListApplications(ctx)
	if err != nil {
		return nil, err
	}
	var result []SessionScope
	for _, app := range apps {
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			q := storage.New(tx)
			if err := q.SetScope(ctx, app.String()); err != nil {
				return err
			}
			rows, err := q.ListRestorableAccounts(ctx, app)
			if err != nil {
				return err
			}
			for _, row := range rows {
				result = append(result, SessionScope{app, row.TenantID, row.ID})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (s *Sessions) state(ctx context.Context, scope SessionScope, state string) (int64, error) {
	var count int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := storage.New(tx)
		if err := q.SetScope(ctx, scope.App.String()); err != nil {
			return err
		}
		var err error
		count, err = q.SetConnectionState(ctx, storage.SetConnectionStateParams{
			ApplicationID: scope.App, TenantID: scope.Tenant, ID: scope.Account, ConnectionState: state,
		})
		return err
	})
	return count, err
}

func (s *Sessions) client(ctx context.Context, scope SessionScope) (*whatsmeow.Client, error) {
	var client *whatsmeow.Client
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := storage.New(tx)
		if err := q.SetScope(ctx, scope.App.String()); err != nil {
			return err
		}
		var err error
		client, err = s.store.LoadClient(ctx, q, scope.App, scope.Tenant, scope.Account)
		return err
	})
	return client, err
}

func (s *Sessions) work(ctx context.Context, scope SessionScope, w *sessionWorker) {
	var delay time.Duration = time.Second
	for ctx.Err() == nil {
		client, err := s.client(ctx, scope)
		if err == nil {
			client.EnableAutoReconnect = false
			terminal := make(chan struct{}, 1)
			client.AddEventHandler(func(event any) {
				switch event.(type) {
				case *events.Message:
					if s.onMessage != nil {
						s.onMessage(scope, event.(*events.Message))
					}
				case *events.Receipt:
					if s.onReceipt != nil {
						s.onReceipt(scope, event.(*events.Receipt))
					}
				case *events.LoggedOut, *events.StreamReplaced, *events.ConnectFailure:
					select {
					case terminal <- struct{}{}:
					default:
					}
				}
			})
			_, _ = s.state(ctx, scope, "connecting")
			err = client.ConnectContext(ctx)
			if err == nil {
				deadline := time.NewTimer(30 * time.Second)
				tick := time.NewTicker(2 * time.Second)
				last := ""
				connected := false
				waiting := true
				for waiting {
					select {
					case <-ctx.Done():
						waiting = false
					case cmd := <-w.downloads:
						if !client.IsLoggedIn() || cmd.ctx.Err() != nil {
							cmd.result <- ErrSessionUnavailable
							continue
						}
						select {
						case s.mediaSlots <- struct{}{}:
							go func() {
								defer func() { <-s.mediaSlots }()
								dctx, cancel := context.WithTimeout(cmd.ctx, 45*time.Second)
								stop := context.AfterFunc(ctx, cancel)
								err := client.DownloadToFile(dctx, cmd.message, &limitedFile{file: cmd.file, limit: (32 << 20) + 64})
								stop()
								cancel()
								cmd.result <- err
							}()
						default:
							cmd.result <- ErrSessionUnavailable
						}
					case cmd := <-w.reads:
						chat, e1 := types.ParseJID(cmd.chat)
						sender, e2 := types.ParseJID(cmd.sender)
						if e1 != nil || e2 != nil || !client.IsLoggedIn() || cmd.ctx.Err() != nil {
							cmd.result <- ErrSessionUnavailable
							continue
						}
						readCtx, cancel := context.WithTimeout(cmd.ctx, 5*time.Second)
						stop := context.AfterFunc(ctx, cancel)
						err := client.MarkRead(readCtx, []types.MessageID{types.MessageID(cmd.id)}, time.Now(), chat, sender)
						stop()
						cancel()
						cmd.result <- err
					case cmd := <-w.sends:
						jid, parseErr := types.ParseJID(cmd.jid)
						if parseErr != nil || !client.IsLoggedIn() || cmd.ctx.Err() != nil {
							cmd.result <- sendResult{err: ErrSessionUnavailable}
							continue
						}
						sendCtx, cancel := context.WithCancel(cmd.ctx)
						stop := context.AfterFunc(ctx, cancel)
						message := &waE2E.Message{Conversation: proto.String(cmd.body)}
						if cmd.forward {
							message = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
								Text: proto.String(cmd.body), ContextInfo: &waE2E.ContextInfo{
									IsForwarded: proto.Bool(true), ForwardingScore: proto.Uint32(1),
								},
							}}
						}
						if cmd.reply != nil {
							participant := cmd.reply.Sender
							if participant == "self" && client.Store.ID != nil {
								participant = client.Store.ID.ToNonAD().String()
							}
							info := &waE2E.ContextInfo{StanzaID: proto.String(cmd.reply.ID),
								QuotedMessage: &waE2E.Message{Conversation: proto.String(cmd.reply.Text)}}
							if participant != "" && participant != "self" {
								info.Participant = proto.String(participant)
							}
							message = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
								Text: proto.String(cmd.body), ContextInfo: info,
							}}
						}
						if cmd.action != nil {
							sender := types.EmptyJID
							if cmd.action.Sender != "self" {
								var err error
								sender, err = types.ParseJID(cmd.action.Sender)
								if err != nil {
									stop()
									cancel()
									cmd.result <- sendResult{err: ErrSessionUnavailable}
									continue
								}
							}
							target := types.MessageID(cmd.action.TargetID)
							switch cmd.action.Kind {
							case "edit":
								message = client.BuildEdit(jid, target, &waE2E.Message{Conversation: proto.String(cmd.action.Body)})
							case "revoke":
								message = client.BuildRevoke(jid, sender, target)
							case "reaction":
								message = client.BuildReaction(jid, sender, target, cmd.action.Body)
							default:
								stop()
								cancel()
								cmd.result <- sendResult{err: ErrSessionUnavailable}
								continue
							}
						}
						response, err := client.SendMessage(sendCtx, jid, message, whatsmeow.SendRequestExtra{ID: types.MessageID(cmd.id)})
						stop()
						cancel()
						cmd.result <- sendResult{at: response.Timestamp, attempted: true, err: err}
					case cmd := <-w.commands:
						if cmd.ctx.Err() != nil || !client.IsLoggedIn() {
							cmd.result <- ErrSessionUnavailable
							continue
						}
						if err := client.Logout(cmd.ctx); err != nil {
							cmd.result <- ErrSessionUnavailable
							continue
						}
						for ctx.Err() == nil {
							if _, err := s.state(ctx, scope, "logged_out"); err == nil {
								cmd.result <- nil
								return
							}
							if !waitSession(ctx, 3*time.Second) {
								break
							}
						}
						cmd.result <- ErrSessionUnavailable
						return
					case <-terminal:
						// Retry persisting a permanent disconnect before stopping.
						client.Disconnect()
						tick.Stop()
						deadline.Stop()
						for ctx.Err() == nil {
							_, e := s.state(ctx, scope, "logged_out")
							if e == nil {
								return
							}
							if !waitSession(ctx, 3*time.Second) {
								return
							}
						}
						return
					case <-deadline.C:
						if !connected {
							waiting = false
						}
					case <-tick.C:
						if client.IsLoggedIn() && client.IsConnected() {
							connected = true
							delay = time.Second
							if last != "connected" {
								if n, e := s.state(ctx, scope, "connected"); e == nil {
									if n == 0 {
										waiting = false
									}
									last = "connected"
								}
							}
						} else if connected {
							waiting = false
						}
					}
				}
				tick.Stop()
				deadline.Stop()
			}
			client.Disconnect()
		}
		if ctx.Err() != nil {
			return
		}
		_, _ = s.state(ctx, scope, "disconnected")
		if !waitSession(ctx, delay) {
			return
		}
		if delay < 30*time.Second {
			delay *= 2
		}
	}
}

func waitSession(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (s *Sessions) Close() {
	s.once.Do(func() { s.cancel(); <-s.done })
}

// MarkRead sends a receipt for a specific incoming message.
func (s *Sessions) MarkRead(ctx context.Context, scope SessionScope, chat, sender, id string) error {
	value, ok := s.controls.Load(scope)
	if !ok {
		return ErrSessionUnavailable
	}
	w := value.(*sessionWorker)
	cmd := readCommand{ctx: ctx, chat: chat, sender: sender, id: id, result: make(chan error, 1)}
	select {
	case w.reads <- cmd:
	case <-w.done:
		return ErrSessionUnavailable
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-cmd.result:
		return err
	case <-w.done:
		return ErrSessionUnavailable
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Logout unlinks a connected device. A successful result is returned only
// after the local account state has been persisted.
func (s *Sessions) Logout(ctx context.Context, scope SessionScope) error {
	value, ok := s.controls.Load(scope)
	if !ok {
		return ErrSessionUnavailable
	}
	w := value.(*sessionWorker)
	cmd := logoutCommand{ctx: ctx, result: make(chan error, 1)}
	select {
	case w.commands <- cmd:
	case <-w.done:
		return ErrSessionUnavailable
	case <-ctx.Done():
		return ErrSessionUnavailable
	}
	select {
	case err := <-cmd.result:
		return err
	case <-ctx.Done():
		return ErrSessionUnavailable
	case <-w.done:
		select {
		case err := <-cmd.result:
			return err
		default:
			return ErrSessionUnavailable
		}
	}
}

// Send reports whether the request may have reached WhatsApp. Callers must
// preserve an uncertain result and reconcile it using the supplied message ID.
func (s *Sessions) Send(ctx context.Context, scope SessionScope, jid, id, body string) (time.Time, bool, error) {
	return s.SendWithReply(ctx, scope, jid, id, body, nil)
}

func (s *Sessions) SendWithReply(ctx context.Context, scope SessionScope, jid, id, body string, reply *ReplyTarget) (time.Time, bool, error) {
	return s.SendText(ctx, scope, jid, id, body, reply, false)
}

func (s *Sessions) SendText(ctx context.Context, scope SessionScope, jid, id, body string, reply *ReplyTarget, forward bool) (time.Time, bool, error) {
	return s.sendMessage(ctx, scope, jid, id, body, reply, forward, nil)
}

func (s *Sessions) SendAction(ctx context.Context, scope SessionScope, jid, id string, action *MessageAction) (time.Time, bool, error) {
	return s.sendMessage(ctx, scope, jid, id, "", nil, false, action)
}

func (s *Sessions) sendMessage(ctx context.Context, scope SessionScope, jid, id, body string, reply *ReplyTarget, forward bool, action *MessageAction) (time.Time, bool, error) {
	value, ok := s.controls.Load(scope)
	if !ok {
		return time.Time{}, false, ErrSessionUnavailable
	}
	w := value.(*sessionWorker)
	cmd := sendCommand{ctx: ctx, jid: jid, id: id, body: body, reply: reply, forward: forward, action: action, result: make(chan sendResult, 1)}
	available := time.NewTimer(2 * time.Second)
	defer available.Stop()
	select {
	case w.sends <- cmd:
	case <-w.done:
		return time.Time{}, false, ErrSessionUnavailable
	case <-ctx.Done():
		return time.Time{}, false, ErrSessionUnavailable
	case <-available.C:
		return time.Time{}, false, ErrSessionUnavailable
	}
	select {
	case result := <-cmd.result:
		return result.at, result.attempted, result.err
	case <-ctx.Done():
		return time.Time{}, true, ErrSessionUnavailable
	case <-w.done:
		select {
		case result := <-cmd.result:
			return result.at, result.attempted, result.err
		default:
			return time.Time{}, true, ErrSessionUnavailable
		}
	}
}
