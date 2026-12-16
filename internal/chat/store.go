package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"whatsapp.apderis.com/gateway/internal/access"
)

var ErrInput = errors.New("invalid_message")
var ErrConflict = errors.New("message_conflict")
var ErrNotFound = errors.New("message_not_found")

type Store struct {
	DB       *pgxpool.Pool
	MediaKey []byte
	MediaDir string
}
type Scope struct{ App, Tenant, Account pgtype.UUID }

func ScopeOf(c access.Claims) Scope { a, t, n, _ := c.IDs(); return Scope{a, t, n} }

func (s *Store) user(ctx context.Context, c access.Claims, fn func(pgx.Tx, Scope) error) error {
	scope := ScopeOf(c)
	return access.Scoped(ctx, s.DB, scope.App, func(tx pgx.Tx) error {
		if err := access.Check(ctx, tx, c); err != nil {
			return err
		}
		return fn(tx, scope)
	})
}

// emit serializes event sequence allocation with the business transaction.
func emit(ctx context.Context, tx pgx.Tx, scope Scope, group bool, kind string, data any) error {
	fields := map[string]any{}
	switch v := data.(type) {
	case map[string]any:
		for k, value := range v {
			fields[k] = value
		}
	case map[string]string:
		for k, value := range v {
			fields[k] = value
		}
	}
	fields["is_group"] = group
	if id, ok := fields["message_id"].(string); ok {
		var revision int64
		var source, direction string
		var actor *string
		var at time.Time
		if err := tx.QueryRow(ctx, "SELECT revision,source,direction,actor_ref,business_at FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4", scope.App, scope.Tenant, scope.Account, id).Scan(&revision, &source, &direction, &actor, &at); err != nil {
			return err
		}
		fields["revision"], fields["source"], fields["direction"], fields["business_at"], fields["is_history"] = revision, source, direction, at, false
		if actor != nil {
			fields["actor_ref"] = *actor
		}
		var sent *time.Time
		var dispatch, category *string
		if err := tx.QueryRow(ctx, "SELECT sent_at,dispatch_ref::text,category FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4", scope.App, scope.Tenant, scope.Account, id).Scan(&sent, &dispatch, &category); err != nil {
			return err
		}
		if sent != nil {
			fields["sent_at"] = *sent
		}
		if dispatch != nil && category != nil {
			fields["dispatch_ref"] = *dispatch
			fields["category"] = *category
		}
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	var seq int64
	err = tx.QueryRow(ctx, "INSERT INTO gateway.chat_streams(application_id,tenant_id,account_id,next_seq) VALUES($1,$2,$3,1) ON CONFLICT(application_id,tenant_id,account_id) DO UPDATE SET next_seq=gateway.chat_streams.next_seq+1 RETURNING next_seq", scope.App, scope.Tenant, scope.Account).Scan(&seq)
	if err != nil {
		return err
	}
	var event string
	err = tx.QueryRow(ctx, "INSERT INTO gateway.chat_events(application_id,tenant_id,account_id,seq,event_type,is_group,data) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id::text", scope.App, scope.Tenant, scope.Account, seq, kind, group, raw).Scan(&event)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO gateway.webhook_deliveries(application_id,endpoint_id,event_id) SELECT application_id,id,$2 FROM gateway.webhook_endpoints WHERE application_id=$1 AND enabled", scope.App, event)
	return err
}

func validBody(body string) bool {
	return utf8.ValidString(body) && len(body) <= 65536 && strings.TrimSpace(body) != "" && !strings.ContainsRune(body, 0)
}

// Ingest stores text or a content marker. Restricted content is never archived.
func (s *Store) Ingest(ctx context.Context, scope Scope, e *events.Message) error {
	if e == nil || e.Message == nil || e.SourceWebMsg != nil {
		return nil
	}
	if handled, err := s.mutate(ctx, scope, e); handled {
		return err
	}
	if e.IsEdit {
		return nil
	}
	jid := e.Info.Chat.ToNonAD()
	if jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer && jid.Server != types.GroupServer {
		return nil
	}
	body := e.Message.GetConversation()
	if body == "" {
		body = e.Message.GetExtendedTextMessage().GetText()
	}
	kind := contentKind(e)
	if kind == "" || (kind == "text" && !validBody(body)) || e.Info.ID == "" || e.Info.Timestamp.IsZero() {
		return nil
	}
	if kind != "text" {
		body = ""
	}
	sender, direction, status := e.Info.Sender.ToNonAD().String(), "inbound", "received"
	if e.Info.IsFromMe {
		sender, direction, status = "self", "outbound", "sent"
	}
	return access.Scoped(ctx, s.DB, scope.App, func(tx pgx.Tx) error {
		var active bool
		if err := tx.QueryRow(ctx, "SELECT ownership_state='active' FROM gateway.accounts WHERE application_id=$1 AND tenant_id=$2 AND id=$3", scope.App, scope.Tenant, scope.Account).Scan(&active); err != nil || !active {
			return err
		}
		var conv string
		err := tx.QueryRow(ctx, "INSERT INTO gateway.conversations(application_id,tenant_id,account_id,chat_jid,is_group,last_message_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(application_id,tenant_id,account_id,chat_jid) DO UPDATE SET last_message_at=greatest(gateway.conversations.last_message_at,EXCLUDED.last_message_at) RETURNING id::text", scope.App, scope.Tenant, scope.Account, jid.String(), e.Info.IsGroup, e.Info.Timestamp).Scan(&conv)
		if err != nil {
			return err
		}
		var message string
		err = tx.QueryRow(ctx, "INSERT INTO gateway.messages(application_id,tenant_id,account_id,conversation_id,wa_id,sender_ref,direction,source,body,business_at,status,content_kind) VALUES($1,$2,$3,$4,$5,$6,$7,'whatsapp',$8,$9,$10,$11) ON CONFLICT(application_id,tenant_id,account_id,conversation_id,wa_id,sender_ref) DO NOTHING RETURNING id::text", scope.App, scope.Tenant, scope.Account, conv, string(e.Info.ID), sender, direction, body, e.Info.Timestamp, status, kind).Scan(&message)
		if errors.Is(err, pgx.ErrNoRows) {
			// A matching outgoing echo can resolve a previously uncertain send.
			if direction == "outbound" {
				err = tx.QueryRow(ctx, "UPDATE gateway.messages SET status='sent',body=CASE WHEN forward_from IS NOT NULL AND body='' AND $8='text' THEN $7 ELSE body END,sent_at=coalesce(sent_at,$6),revision=revision+1 WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND conversation_id=$4 AND wa_id=$5 AND sender_ref='self' AND status IN ('sending','unknown') RETURNING id::text", scope.App, scope.Tenant, scope.Account, conv, string(e.Info.ID), e.Info.Timestamp, body, kind).Scan(&message)
				if err == nil {
					return emit(ctx, tx, scope, e.Info.IsGroup, "message.status", map[string]any{"conversation_id": conv, "message_id": message, "status": "sent"})
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			return nil
		}
		if err != nil {
			return err
		}
		if err = s.saveMedia(ctx, tx, scope, message, kind, e); err != nil {
			return err
		}
		return emit(ctx, tx, scope, e.Info.IsGroup, "message.created", map[string]any{"conversation_id": conv, "message_id": message, "status": status, "source": "whatsapp", "direction": direction, "business_at": e.Info.Timestamp})
	})
}

type Message struct {
	ID           string    `json:"message_id"`
	Conversation string    `json:"conversation_id"`
	Body         string    `json:"text"`
	Direction    string    `json:"direction"`
	Source       string    `json:"source"`
	Status       string    `json:"status"`
	At           time.Time `json:"business_at"`
	Kind         string    `json:"content_kind"`
	Viewed       bool      `json:"viewed"`
	ReplyTo      *string   `json:"reply_to,omitempty"`
	ForwardFrom  *string   `json:"forward_from,omitempty"`
	Reaction     string    `json:"reaction,omitempty"`
	CanModify    bool      `json:"can_modify,omitempty"`
}

type Conversation struct {
	ID     string    `json:"conversation_id"`
	Peer   string    `json:"peer"`
	Group  bool      `json:"is_group"`
	At     time.Time `json:"last_message_at"`
	Unread int64     `json:"unread_count"`
}

func (s *Store) Conversations(ctx context.Context, c access.Claims) ([]Conversation, error) {
	out := []Conversation{}
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		rows, err := tx.Query(ctx, "SELECT v.id::text,v.chat_jid,v.is_group,v.last_message_at,(SELECT count(*) FROM gateway.messages m WHERE m.application_id=v.application_id AND m.tenant_id=v.tenant_id AND m.account_id=v.account_id AND m.conversation_id=v.id AND m.direction='inbound' AND NOT EXISTS(SELECT 1 FROM gateway.message_views r WHERE r.application_id=m.application_id AND r.tenant_id=m.tenant_id AND r.account_id=m.account_id AND r.message_id=m.id AND r.user_ref=$5)) FROM gateway.conversations v WHERE v.application_id=$1 AND v.tenant_id=$2 AND v.account_id=$3 AND (NOT v.is_group OR $4) ORDER BY v.last_message_at DESC,v.id DESC LIMIT 200", n.App, n.Tenant, n.Account, c.Has("whatsapp.group"), c.User)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v Conversation
			if err := rows.Scan(&v.ID, &v.Peer, &v.Group, &v.At, &v.Unread); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Store) History(ctx context.Context, c access.Claims, conv string, before time.Time) ([]Message, error) {
	if _, err := uuid.Parse(conv); err != nil {
		return nil, ErrInput
	}
	if before.IsZero() {
		before = time.Now().Add(time.Minute)
	}
	out := []Message{}
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		var visible bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gateway.conversations WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4 AND (NOT is_group OR $5))", n.App, n.Tenant, n.Account, conv, c.Has("whatsapp.group")).Scan(&visible); err != nil {
			return err
		}
		if !visible {
			return ErrNotFound
		}
		rows, err := tx.Query(ctx, "SELECT m.id::text,m.conversation_id::text,m.body,m.direction,m.source,m.status,m.business_at,m.content_kind,EXISTS(SELECT 1 FROM gateway.message_views r WHERE r.application_id=m.application_id AND r.tenant_id=m.tenant_id AND r.account_id=m.account_id AND r.message_id=m.id AND r.user_ref=$6),m.reply_to::text,m.forward_from::text,coalesce((SELECT reaction FROM gateway.message_reactions r WHERE r.application_id=m.application_id AND r.tenant_id=m.tenant_id AND r.account_id=m.account_id AND r.message_id=m.id),''),coalesce(m.actor_ref=$6 AND m.source='apderis' AND m.direction='outbound' AND m.status='sent',false) FROM gateway.messages m WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND m.conversation_id=$4 AND m.business_at<$5 ORDER BY m.business_at DESC,m.id DESC LIMIT 100", n.App, n.Tenant, n.Account, conv, before, c.User)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m Message
			if err := rows.Scan(&m.ID, &m.Conversation, &m.Body, &m.Direction, &m.Source, &m.Status, &m.At, &m.Kind, &m.Viewed, &m.ReplyTo, &m.ForwardFrom, &m.Reaction, &m.CanModify); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Store) Queue(ctx context.Context, c access.Claims, conv, body, key string, schedule ...time.Time) (string, error) {
	return s.queue(ctx, c, conv, body, key, "", "", schedule...)
}

func (s *Store) QueueReply(ctx context.Context, c access.Claims, conv, body, key, reply string, schedule ...time.Time) (string, error) {
	if _, err := uuid.Parse(reply); err != nil {
		return "", ErrInput
	}
	return s.queue(ctx, c, conv, body, key, reply, "", schedule...)
}

func (s *Store) QueueForward(ctx context.Context, c access.Claims, conv, source, key string) (string, error) {
	if _, err := uuid.Parse(source); err != nil {
		return "", ErrInput
	}
	return s.queue(ctx, c, conv, "", key, "", source)
}

func (s *Store) queue(ctx context.Context, c access.Claims, conv, body, key, reply, forward string, schedule ...time.Time) (string, error) {
	if !c.Has("whatsapp.send") || !c.Has("whatsapp.view") {
		return "", access.ErrDenied
	}
	if _, err := uuid.Parse(conv); err != nil || (forward == "" && !validBody(body)) || len(key) < 1 || len(key) > 128 {
		return "", ErrInput
	}
	for _, b := range key {
		if b < 33 || b > 126 {
			return "", ErrInput
		}
	}
	kh := sha256.Sum256([]byte(key))
	var sendAt *time.Time
	payload := conv + "\x00" + body
	if reply != "" {
		payload += "\x00reply:" + reply
	}
	if forward != "" {
		payload += "\x00forward:" + forward
	}
	if len(schedule) > 0 && !schedule[0].IsZero() {
		at := schedule[0].UTC().Truncate(time.Microsecond)
		sendAt = &at
		payload += "\x00" + at.Format(time.RFC3339Nano)
	}
	ph := sha256.Sum256([]byte(payload))
	auth, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	var id string
	err = s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", n.Account.String()+":"+c.User+":"+hex.EncodeToString(kh[:])); err != nil {
			return err
		}
		var group bool
		err := tx.QueryRow(ctx, "SELECT c.is_group FROM gateway.conversations c JOIN gateway.accounts a ON a.application_id=c.application_id AND a.tenant_id=c.tenant_id AND a.id=c.account_id WHERE c.application_id=$1 AND c.tenant_id=$2 AND c.account_id=$3 AND c.id=$4 AND a.ownership_state='active'", n.App, n.Tenant, n.Account, conv).Scan(&group)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if group && !c.Has("whatsapp.group") {
			return ErrNotFound
		}
		var existingHash []byte
		err = tx.QueryRow(ctx, "SELECT id::text,payload_hash FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND actor_ref=$4 AND key_hash=$5", n.App, n.Tenant, n.Account, c.User, kh[:]).Scan(&id, &existingHash)
		if err == nil {
			if string(existingHash) != string(ph[:]) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if reply != "" {
			var visible bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND conversation_id=$4 AND id=$5 AND content_kind='text' AND status IN ('sent','received'))", n.App, n.Tenant, n.Account, conv, reply).Scan(&visible); err != nil {
				return err
			}
			if !visible {
				return ErrNotFound
			}
		}
		var forwardID, forwardRevision any
		if forward != "" {
			_, revision, err := forwardText(ctx, tx, n, forward, c.Has("whatsapp.group"))
			if err != nil {
				return err
			}
			forwardID, forwardRevision = forward, revision
		}
		state := "queued"
		if sendAt != nil {
			if !sendAt.After(time.Now()) || !access.HasIntrospection(ctx, tx, n.App) {
				return ErrInput
			}
			state = "scheduled"
		}
		waid := strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", ""))
		var replyID any
		if reply != "" {
			replyID = reply
		}
		err = tx.QueryRow(ctx, "INSERT INTO gateway.messages(application_id,tenant_id,account_id,conversation_id,wa_id,sender_ref,direction,source,actor_ref,permission_version,auth_claims,body,business_at,status,key_hash,payload_hash,expires_at,available_at,reply_to,forward_from,forward_revision) VALUES($1,$2,$3,$4,$5,'self','outbound','apderis',$6,$7,$8,$9,coalesce($12::timestamptz,clock_timestamp()),$13,$10,$11,coalesce($12::timestamptz,clock_timestamp())+interval '15 minutes',coalesce($12::timestamptz,clock_timestamp()),$14,$15,$16) RETURNING id::text", n.App, n.Tenant, n.Account, conv, waid, c.User, c.Version, auth, body, kh[:], ph[:], sendAt, state, replyID, forwardID, forwardRevision).Scan(&id)
		if err != nil {
			return err
		}
		return emit(ctx, tx, n, group, "message.created", map[string]any{"conversation_id": conv, "message_id": id, "status": state, "source": "apderis", "direction": "outbound", "actor_ref": c.User})
	})
	return id, err
}

func (s *Store) Message(ctx context.Context, c access.Claims, id string) (Message, error) {
	var m Message
	if _, err := uuid.Parse(id); err != nil {
		return m, ErrInput
	}
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		err := tx.QueryRow(ctx, "SELECT m.id::text,m.conversation_id::text,m.body,m.direction,m.source,m.status,m.business_at,m.content_kind FROM gateway.messages m JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id AND v.account_id=m.account_id AND v.id=m.conversation_id WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND m.id=$4 AND (NOT v.is_group OR $5)", n.App, n.Tenant, n.Account, id, c.Has("whatsapp.group")).Scan(&m.ID, &m.Conversation, &m.Body, &m.Direction, &m.Source, &m.Status, &m.At, &m.Kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return m, err
}

func (s *Store) Search(ctx context.Context, c access.Claims, term string) ([]Message, error) {
	return s.SearchFiltered(ctx, c, term, "", nil, nil)
}

func (s *Store) SearchFiltered(ctx context.Context, c access.Claims, term, actor string, from, to *time.Time) ([]Message, error) {
	if !validBody(term) || len(term) > 256 {
		return nil, ErrInput
	}
	if len(actor) > 255 || (from != nil && to != nil && !from.Before(*to)) {
		return nil, ErrInput
	}
	pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(term) + "%"
	out := []Message{}
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		rows, err := tx.Query(ctx, `SELECT m.id::text,m.conversation_id::text,m.body,m.direction,m.source,m.status,m.business_at,m.content_kind
			FROM gateway.messages m JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id AND v.account_id=m.account_id AND v.id=m.conversation_id
			WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND (NOT v.is_group OR $4)
			AND ((m.content_kind='text' AND lower(m.body) LIKE lower($5)) OR lower(v.chat_jid) LIKE lower($5))
			AND ($6::text='' OR m.actor_ref=$6) AND ($7::timestamptz IS NULL OR m.business_at>=$7)
			AND ($8::timestamptz IS NULL OR m.business_at<$8) ORDER BY m.business_at DESC,m.id DESC LIMIT 100`,
			n.App, n.Tenant, n.Account, c.Has("whatsapp.group"), pattern, actor, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m Message
			if err := rows.Scan(&m.ID, &m.Conversation, &m.Body, &m.Direction, &m.Source, &m.Status, &m.At, &m.Kind); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}
