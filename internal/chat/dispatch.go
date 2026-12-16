package chat

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
)

type Dispatch struct {
	Ref       string     `json:"dispatch_ref"`
	Recipient string     `json:"recipient"`
	Text      string     `json:"text"`
	Category  string     `json:"category"`
	SendAt    *time.Time `json:"send_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

var phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)

func ConfigureDispatch(ctx context.Context, db *pgxpool.Pool, app pgtype.UUID, endpoint string) error {
	if endpoint != "" {
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path == "" ||
			(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"))) {
			return ErrInput
		}
	}
	return access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		if endpoint == "" {
			_, err := tx.Exec(ctx, "DELETE FROM gateway.dispatch_config WHERE application_id=$1", app)
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO gateway.dispatch_config(application_id,authorization_url) VALUES($1,$2) ON CONFLICT(application_id) DO UPDATE SET authorization_url=EXCLUDED.authorization_url", app, endpoint)
		return err
	})
}

// QueueDispatch accepts a backend-authorized business notification. The
// application must confirm its continuing relevance before each send attempt.
func (s *Store) QueueDispatch(ctx context.Context, n Scope, d Dispatch) (string, error) {
	if _, err := uuid.Parse(d.Ref); err != nil || !phonePattern.MatchString(d.Recipient) || !validBody(d.Text) {
		return "", ErrInput
	}
	switch d.Category {
	case "transaction", "invoice", "reminder", "campaign":
	default:
		return "", ErrInput
	}
	raw, _ := json.Marshal(d)
	hash := sha256.Sum256(raw)
	now := time.Now().UTC()
	at := now
	if d.SendAt != nil {
		at = d.SendAt.UTC()
	}
	if at.After(now.Add(30 * 24 * time.Hour)) {
		return "", ErrInput
	}
	expires := at.Add(24 * time.Hour)
	if d.Category == "reminder" || d.Category == "campaign" {
		if d.ExpiresAt == nil || !d.ExpiresAt.After(at) || d.ExpiresAt.After(at.Add(30*24*time.Hour)) {
			return "", ErrInput
		}
		expires = d.ExpiresAt.UTC()
	} else if d.ExpiresAt != nil {
		return "", ErrInput
	}
	var id string
	err := access.Scoped(ctx, s.DB, n.App, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,3))", n.App.String()+":"+n.Tenant.String()+":"+d.Ref); err != nil {
			return err
		}
		var existing []byte
		err := tx.QueryRow(ctx, "SELECT id::text,payload_hash FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND dispatch_ref=$3", n.App, n.Tenant, d.Ref).Scan(&id, &existing)
		if err == nil {
			if !hmac.Equal(existing, hash[:]) {
				return ErrConflict
			}
			var same bool
			if err = tx.QueryRow(ctx, "SELECT account_id=$4 FROM gateway.messages WHERE application_id=$1 AND tenant_id=$2 AND dispatch_ref=$3", n.App, n.Tenant, d.Ref, n.Account).Scan(&same); err != nil {
				return err
			}
			if !same {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if at.Before(now.Add(-30*24*time.Hour)) || !expires.After(now) {
			return ErrInput
		}
		var ok bool
		err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gateway.accounts WHERE application_id=$1 AND tenant_id=$2 AND id=$3 AND ownership_state='active') AND EXISTS(SELECT 1 FROM gateway.dispatch_config WHERE application_id=$1)", n.App, n.Tenant, n.Account).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		jid := strings.TrimPrefix(d.Recipient, "+") + "@s.whatsapp.net"
		var conv string
		err = tx.QueryRow(ctx, "INSERT INTO gateway.conversations(application_id,tenant_id,account_id,chat_jid,is_group,last_message_at) VALUES($1,$2,$3,$4,false,$5) ON CONFLICT(application_id,tenant_id,account_id,chat_jid) DO UPDATE SET last_message_at=greatest(gateway.conversations.last_message_at,EXCLUDED.last_message_at) RETURNING id::text", n.App, n.Tenant, n.Account, jid, at).Scan(&conv)
		if err != nil {
			return err
		}
		waid := strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", ""))
		state := "queued"
		if at.After(now) {
			state = "scheduled"
		}
		err = tx.QueryRow(ctx, "INSERT INTO gateway.messages(application_id,tenant_id,account_id,conversation_id,wa_id,sender_ref,direction,source,body,business_at,status,payload_hash,expires_at,available_at,dispatch_ref,category) VALUES($1,$2,$3,$4,$5,'self','outbound','apderis',$6,$7,$8,$9,$10,$7,$11,$12) RETURNING id::text", n.App, n.Tenant, n.Account, conv, waid, d.Text, at, state, hash[:], expires, d.Ref, d.Category).Scan(&id)
		if err != nil {
			return err
		}
		return emit(ctx, tx, n, false, "message.created", map[string]string{"message_id": id, "conversation_id": conv, "status": state})
	})
	return id, err
}

// AuthorizeDispatch asks the application to recheck consent and relevance.
func AuthorizeDispatch(ctx context.Context, db *pgxpool.Pool, j Job) error {
	var endpoint string
	var key []byte
	err := access.Scoped(ctx, db, j.Scope.App, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT c.authorization_url,a.key_hash FROM gateway.dispatch_config c JOIN gateway.applications a ON a.id=c.application_id WHERE c.application_id=$1 AND a.enabled", j.Scope.App).Scan(&endpoint, &key)
	})
	if err != nil {
		return access.ErrUnavailable
	}
	hash := sha256.Sum256([]byte(j.Body))
	body, _ := json.Marshal(map[string]string{"application_id": j.Scope.App.String(), "tenant_id": j.Scope.Tenant.String(), "account_id": j.Scope.Account.String(), "dispatch_ref": j.DispatchRef, "category": j.Category, "recipient": "+" + strings.TrimSuffix(j.JID, "@s.whatsapp.net"), "text_sha256": hex.EncodeToString(hash[:])})
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(stamp + "."))
	_, _ = mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return access.ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OWAFS-Timestamp", stamp)
	req.Header.Set("X-OWAFS-Signature", "v1="+hex.EncodeToString(mac.Sum(nil)))
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return access.ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return access.ErrUnavailable
	}
	var answer struct {
		Allowed bool `json:"allowed"`
	}
	if json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4096)).Decode(&answer) != nil {
		return access.ErrUnavailable
	}
	if !answer.Allowed {
		return access.ErrDenied
	}
	return nil
}
