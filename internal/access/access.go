package access

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var ErrDenied = errors.New("access_denied")
var ErrInput = errors.New("invalid_access_request")

type Claims struct {
	Issuer      string   `json:"iss"`
	Audience    string   `json:"aud"`
	App         string   `json:"app_id"`
	Tenant      string   `json:"tenant_id"`
	Account     string   `json:"account_id"`
	User        string   `json:"sub"`
	Version     int64    `json:"permission_version"`
	Permissions []string `json:"permissions"`
	Issued      int64    `json:"iat"`
	Expires     int64    `json:"exp"`
	KeyHash     string   `json:"key_hash,omitempty"`
}

func (c Claims) Has(permission string) bool {
	for _, p := range c.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}

func id(raw string) (pgtype.UUID, bool) {
	var v pgtype.UUID
	err := v.Scan(raw)
	return v, err == nil && v.Valid && v.String() == raw
}

func (c Claims) IDs() (pgtype.UUID, pgtype.UUID, pgtype.UUID, bool) {
	a, x := id(c.App)
	t, y := id(c.Tenant)
	n, z := id(c.Account)
	return a, t, n, x && y && z
}

func Scoped(ctx context.Context, db *pgxpool.Pool, app pgtype.UUID, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := storage.New(tx).SetScope(ctx, app.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}

func Configure(ctx context.Context, db *pgxpool.Pool, app pgtype.UUID, key string, origins []string, introspection ...string) error {
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize || len(origins) == 0 || len(origins) > 20 {
		return ErrInput
	}
	for _, origin := range origins {
		if !validOrigin(origin) {
			return ErrInput
		}
	}
	endpoint := ""
	if len(introspection) > 0 {
		endpoint = introspection[0]
	}
	if endpoint != "" && !validEndpoint(endpoint) {
		return ErrInput
	}
	return Scoped(ctx, db, app, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO gateway.browser_config(application_id,public_key,origins,introspection_url) VALUES($1,$2,$3,nullif($4,'')) ON CONFLICT(application_id) DO UPDATE SET public_key=EXCLUDED.public_key, origins=EXCLUDED.origins,introspection_url=EXCLUDED.introspection_url", app, pub, origins, endpoint)
		return err
	})
}

func Revoke(ctx context.Context, db *pgxpool.Pool, app, tenant pgtype.UUID, user string, version int64) error {
	if strings.TrimSpace(user) == "" || len(user) > 255 || version < 1 {
		return ErrInput
	}
	return Scoped(ctx, db, app, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO gateway.permission_versions(application_id,tenant_id,user_ref,min_version) VALUES($1,$2,$3,$4) ON CONFLICT(application_id,tenant_id,user_ref) DO UPDATE SET min_version=greatest(gateway.permission_versions.min_version,EXCLUDED.min_version)", app, tenant, user, version)
		return err
	})
}

func Check(ctx context.Context, tx pgx.Tx, c Claims) error {
	return check(ctx, tx, c, true)
}

// CheckGrant rechecks a previously verified, stored grant for a scheduled job.
// Its caller must also require a successful online permission check.
func CheckGrant(ctx context.Context, tx pgx.Tx, c Claims) error {
	return check(ctx, tx, c, false)
}

func check(ctx context.Context, tx pgx.Tx, c Claims, enforceExpiry bool) error {
	a, t, n, ok := c.IDs()
	now := time.Now().Unix()
	if !ok || c.User == "" || len(c.User) > 255 || c.Version < 1 || c.Issuer != "owafs:"+c.App ||
		c.Audience != "owafs-whatsapp" || c.Issued > now+30 || (enforceExpiry && c.Expires <= now) ||
		c.Expires <= c.Issued || c.Expires-c.Issued > 300 {
		return ErrDenied
	}
	var state string
	if err := tx.QueryRow(ctx, "SELECT ownership_state FROM gateway.accounts WHERE application_id=$1 AND tenant_id=$2 AND id=$3", a, t, n).Scan(&state); err != nil {
		return ErrDenied
	}
	if state != "active" && (state != "archived" || !c.Has("whatsapp.archive")) {
		return ErrDenied
	}
	var allowed bool
	err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gateway.accounts a JOIN gateway.applications p ON p.id=a.application_id WHERE a.application_id=$1 AND a.tenant_id=$2 AND a.id=$3 AND a.ownership_state IN ('active','archived') AND p.enabled) AND coalesce((SELECT min_version FROM gateway.permission_versions WHERE application_id=$1 AND tenant_id=$2 AND user_ref=$4),1) <= $5", a, t, n, c.User, c.Version).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrDenied
	}
	var key []byte
	if err := tx.QueryRow(ctx, "SELECT public_key FROM gateway.browser_config WHERE application_id=$1", a).Scan(&key); err != nil {
		return ErrDenied
	}
	hash := sha256.Sum256(key)
	if c.KeyHash != hex.EncodeToString(hash[:]) {
		return ErrDenied
	}
	return nil
}

func Current(ctx context.Context, db *pgxpool.Pool, c Claims) error {
	a, _, _, ok := c.IDs()
	if !ok {
		return ErrDenied
	}
	return Scoped(ctx, db, a, func(tx pgx.Tx) error { return Check(ctx, tx, c) })
}

func CurrentOrigin(ctx context.Context, db *pgxpool.Pool, c Claims, origin string) error {
	a, _, _, ok := c.IDs()
	if !ok {
		return ErrDenied
	}
	err := Scoped(ctx, db, a, func(tx pgx.Tx) error {
		if err := Check(ctx, tx, c); err != nil {
			return err
		}
		var allowed bool
		err := tx.QueryRow(ctx, "SELECT $2=ANY(origins) FROM gateway.browser_config WHERE application_id=$1", a, origin).Scan(&allowed)
		if err != nil || !allowed {
			return ErrDenied
		}
		return nil
	})
	if err != nil {
		return err
	}
	return Introspect(ctx, db, c)
}

func Verify(ctx context.Context, db *pgxpool.Pool, token string) (Claims, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(token) > 8192 || len(parts) != 3 {
		return c, ErrDenied
	}
	decode := base64.RawURLEncoding.DecodeString
	h, e1 := decode(parts[0])
	p, e2 := decode(parts[1])
	sig, e3 := decode(parts[2])
	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if e1 != nil || e2 != nil || e3 != nil || json.Unmarshal(h, &header) != nil ||
		header.Alg != "EdDSA" || header.Typ != "JWT" || json.Unmarshal(p, &c) != nil {
		return Claims{}, ErrDenied
	}
	a, _, _, ok := c.IDs()
	if !ok {
		return Claims{}, ErrDenied
	}
	err := Scoped(ctx, db, a, func(tx pgx.Tx) error {
		var key []byte
		if err := tx.QueryRow(ctx, "SELECT public_key FROM gateway.browser_config WHERE application_id=$1", a).Scan(&key); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrDenied
			}
			return err
		}
		if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), sig) {
			return ErrDenied
		}
		hash := sha256.Sum256(key)
		c.KeyHash = hex.EncodeToString(hash[:])
		return Check(ctx, tx, c)
	})
	if err != nil {
		return Claims{}, err
	}
	if err := Introspect(ctx, db, c); err != nil {
		return Claims{}, err
	}
	return c, nil
}

func Ticket(ctx context.Context, db *pgxpool.Pool, c Claims) (string, error) {
	a, t, n, ok := c.IDs()
	if !ok {
		return "", ErrDenied
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	token := a.String() + "." + base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(token))
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	expires := time.Now().Add(30 * time.Second)
	if end := time.Unix(c.Expires, 0); end.Before(expires) {
		expires = end
	}
	err = Scoped(ctx, db, a, func(tx pgx.Tx) error {
		if err := Check(ctx, tx, c); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO gateway.realtime_tickets(token_hash,application_id,tenant_id,account_id,claims,expires_at) VALUES($1,$2,$3,$4,$5,$6)", hash[:], a, t, n, data, expires)
		return err
	})
	return token, err
}

func Consume(ctx context.Context, db *pgxpool.Pool, token, origin string) (Claims, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(parts) != 2 || len(token) > 128 {
		return c, ErrDenied
	}
	parsed, err := uuid.Parse(parts[0])
	if err != nil {
		return c, ErrDenied
	}
	a, ok := id(parsed.String())
	if !ok {
		return c, ErrDenied
	}
	hash := sha256.Sum256([]byte(token))
	err = Scoped(ctx, db, a, func(tx pgx.Tx) error {
		var origins []string
		if err := tx.QueryRow(ctx, "SELECT origins FROM gateway.browser_config WHERE application_id=$1", a).Scan(&origins); err != nil {
			return ErrDenied
		}
		allowed := false
		for _, o := range origins {
			if o == origin {
				allowed = true
			}
		}
		if !allowed {
			return ErrDenied
		}
		var data []byte
		if err := tx.QueryRow(ctx, "DELETE FROM gateway.realtime_tickets WHERE token_hash=$1 AND application_id=$2 AND expires_at>clock_timestamp() RETURNING claims", hash[:], a).Scan(&data); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrDenied
			}
			return err
		}
		if json.Unmarshal(data, &c) != nil {
			return ErrDenied
		}
		return Check(ctx, tx, c)
	})
	return c, err
}
