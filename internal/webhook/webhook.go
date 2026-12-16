package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var ErrInput = errors.New("invalid_webhook_url")

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Path == "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}

// Configure replaces the destination. Existing deliveries never move to the
// new destination. An empty URL disables delivery.
func Configure(ctx context.Context, db *pgxpool.Pool, app pgtype.UUID, raw string) (string, error) {
	if raw != "" && !validURL(raw) {
		return "", ErrInput
	}
	var id string
	err := access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1))", app.String()); err != nil {
			return err
		}
		var oldURL string
		err := tx.QueryRow(ctx, "SELECT id::text,url FROM gateway.webhook_endpoints WHERE application_id=$1 AND enabled", app).Scan(&id, &oldURL)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && oldURL == raw {
			return nil
		}
		if _, err = tx.Exec(ctx, "UPDATE gateway.webhook_endpoints SET enabled=false WHERE application_id=$1 AND enabled", app); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE gateway.webhook_deliveries SET state='dead',lease_until=NULL WHERE application_id=$1 AND state IN ('queued','delivering')", app); err != nil {
			return err
		}
		id = ""
		if raw == "" {
			return nil
		}
		return tx.QueryRow(ctx, "INSERT INTO gateway.webhook_endpoints(application_id,url) VALUES($1,$2) RETURNING id::text", app, raw).Scan(&id)
	})
	return id, err
}

func Retry(ctx context.Context, db *pgxpool.Pool, app pgtype.UUID, event string) (bool, error) {
	var changed bool
	err := access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE gateway.webhook_deliveries d SET state='queued',attempts=0,next_at=clock_timestamp(),lease_until=NULL WHERE d.application_id=$1 AND d.event_id=$2 AND d.state='dead' AND EXISTS(SELECT 1 FROM gateway.webhook_endpoints e WHERE e.application_id=d.application_id AND e.id=d.endpoint_id AND e.enabled)", app, event)
		if err == nil {
			changed = tag.RowsAffected() > 0
		}
		return err
	})
	return changed, err
}

func signature(key []byte, endpoint, stamp string, body []byte) string {
	derive := hmac.New(sha256.New, key)
	_, _ = derive.Write([]byte("webhook:" + endpoint))
	mac := hmac.New(sha256.New, derive.Sum(nil))
	_, _ = mac.Write([]byte(stamp + "."))
	_, _ = mac.Write(body)
	return "v1=" + hex.EncodeToString(mac.Sum(nil))
}

type delivery struct {
	app                  pgtype.UUID
	endpoint, event, url string
	key, body            []byte
	attempts             int
}

func claim(ctx context.Context, db *pgxpool.Pool, app pgtype.UUID) (*delivery, error) {
	var d delivery
	d.app = app
	err := access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
		var tenant, account, kind, external string
		var at time.Time
		var data []byte
		err := tx.QueryRow(ctx, "SELECT d.endpoint_id::text,d.event_id::text,e.url,p.key_hash,d.attempts,c.tenant_id::text,c.account_id::text,t.external_id,c.event_type,c.occurred_at,c.data FROM gateway.webhook_deliveries d JOIN gateway.webhook_endpoints e ON e.application_id=d.application_id AND e.id=d.endpoint_id JOIN gateway.chat_events c ON c.application_id=d.application_id AND c.id=d.event_id JOIN gateway.tenants t ON t.application_id=c.application_id AND t.id=c.tenant_id JOIN gateway.applications p ON p.id=d.application_id WHERE d.application_id=$1 AND e.enabled AND p.enabled AND ((d.state='queued' AND d.next_at<=clock_timestamp()) OR (d.state='delivering' AND d.lease_until<=clock_timestamp())) ORDER BY d.next_at FOR UPDATE OF d SKIP LOCKED LIMIT 1", app).Scan(&d.endpoint, &d.event, &d.url, &d.key, &d.attempts, &tenant, &account, &external, &kind, &at, &data)
		if err != nil {
			return err
		}
		d.attempts++
		d.body, err = json.Marshal(map[string]any{"event_id": d.event, "application_id": app.String(), "tenant_id": tenant, "tenant_external_id": external, "account_id": account, "type": kind, "occurred_at": at, "data": json.RawMessage(data)})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE gateway.webhook_deliveries SET state='delivering',attempts=$4,lease_until=clock_timestamp()+interval '30 seconds' WHERE application_id=$1 AND endpoint_id=$2 AND event_id=$3", app, d.endpoint, d.event, d.attempts)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func deliver(ctx context.Context, d *delivery) int {
	if !validURL(d.url) {
		return 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, bytes.NewReader(d.body))
	if err != nil {
		return 0
	}
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OWAFS-Endpoint", d.endpoint)
	req.Header.Set("X-OWAFS-Timestamp", stamp)
	req.Header.Set("X-OWAFS-Signature", signature(d.key, d.endpoint, stamp, d.body))
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode
}

func finish(ctx context.Context, db *pgxpool.Pool, d *delivery, code int) error {
	state := "queued"
	if code >= 200 && code < 300 {
		state = "delivered"
	} else if d.attempts >= 12 {
		state = "dead"
	}
	seconds := 1 << min(d.attempts, 11)
	if seconds > 3600 {
		seconds = 3600
	}
	return access.Scoped(ctx, db, d.app, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE gateway.webhook_deliveries SET state=$4,lease_until=NULL,last_status=$5,next_at=clock_timestamp()+($6 * interval '1 second') WHERE application_id=$1 AND endpoint_id=$2 AND event_id=$3 AND state='delivering' AND attempts=$7", d.app, d.endpoint, d.event, state, code, seconds, d.attempts)
		return err
	})
}

func Run(ctx context.Context, db *pgxpool.Pool, warn func(string)) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		apps, err := storage.New(db).ListApplications(ctx)
		if err != nil && ctx.Err() == nil {
			warn("webhook_list_failed")
		}
		for _, app := range apps {
			d, err := claim(ctx, db, app)
			if err != nil {
				if ctx.Err() == nil {
					warn("webhook_claim_failed")
				}
				continue
			}
			if d == nil {
				continue
			}
			code := deliver(ctx, d)
			save, stop := context.WithTimeout(context.Background(), 5*time.Second)
			err = finish(save, db, d, code)
			stop()
			if err != nil {
				warn("webhook_result_save_failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
