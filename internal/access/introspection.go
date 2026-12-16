package access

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
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var ErrUnavailable = errors.New("access_verification_unavailable")

// VerifyReadGrant rechecks a stored view action before sending a receipt.
func VerifyReadGrant(ctx context.Context, db *pgxpool.Pool, c Claims) error {
	a, t, n, ok := c.IDs()
	if !ok || !c.Has("whatsapp.view") {
		return ErrDenied
	}
	err := Scoped(ctx, db, a, func(tx pgx.Tx) error {
		if err := Check(ctx, tx, c); err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRow(ctx, "SELECT ownership_state='active' FROM gateway.accounts WHERE application_id=$1 AND tenant_id=$2 AND id=$3", a, t, n).Scan(&active); err != nil || !active {
			return ErrDenied
		}
		return nil
	})
	if err != nil {
		return err
	}
	return Introspect(ctx, db, c)
}

func HasIntrospection(ctx context.Context, tx pgx.Tx, app pgtype.UUID) bool {
	var configured bool
	return tx.QueryRow(ctx, "SELECT introspection_url IS NOT NULL FROM gateway.browser_config WHERE application_id=$1", app).Scan(&configured) == nil && configured
}

func AllowedOrigin(ctx context.Context, db *pgxpool.Pool, origin string) bool {
	if !validOrigin(origin) || strings.ContainsAny(origin, "\r\n") {
		return false
	}
	apps, err := storage.New(db).ListApplications(ctx)
	if err != nil {
		return false
	}
	for _, a := range apps {
		var allowed bool
		err = Scoped(ctx, db, a, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT $2=ANY(origins) FROM gateway.browser_config WHERE application_id=$1", a, origin).Scan(&allowed)
		})
		if err == nil && allowed {
			return true
		}
	}
	return false
}

func OriginFor(ctx context.Context, db *pgxpool.Pool, c Claims, origin string) bool {
	a, _, _, ok := c.IDs()
	if !ok || !validOrigin(origin) {
		return false
	}
	var allowed bool
	err := Scoped(ctx, db, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT $2=ANY(origins) FROM gateway.browser_config WHERE application_id=$1", a, origin).Scan(&allowed)
	})
	return err == nil && allowed
}

func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path == "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}

// Introspect checks current application permissions when a callback is configured.
// The application API-key hash is the shared HMAC key.
func Introspect(ctx context.Context, db *pgxpool.Pool, c Claims, required ...bool) error {
	a, t, _, ok := c.IDs()
	if !ok {
		return ErrDenied
	}
	var endpoint *string
	var key []byte
	var external string
	err := Scoped(ctx, db, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT b.introspection_url,p.key_hash,t.external_id FROM gateway.browser_config b JOIN gateway.applications p ON p.id=b.application_id JOIN gateway.tenants t ON t.application_id=b.application_id WHERE b.application_id=$1 AND t.id=$2 AND p.enabled", a, t).Scan(&endpoint, &key, &external)
	})
	if err != nil {
		return ErrUnavailable
	}
	if endpoint == nil {
		if len(required) > 0 && required[0] {
			return ErrDenied
		}
		return nil
	}
	if !validEndpoint(*endpoint) {
		return ErrUnavailable
	}
	body, err := json.Marshal(map[string]any{"tenant_external_id": external, "user_ref": c.User, "permission_version": c.Version, "permissions": c.Permissions})
	if err != nil {
		return ErrUnavailable
	}
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(stamp + "."))
	_, _ = mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, *endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OWAFS-Timestamp", stamp)
	req.Header.Set("X-OWAFS-Signature", "v1="+hex.EncodeToString(mac.Sum(nil)))
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrUnavailable
	}
	var result struct {
		Allowed bool `json:"allowed"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result) != nil {
		return ErrUnavailable
	}
	if !result.Allowed {
		return ErrDenied
	}
	return nil
}
