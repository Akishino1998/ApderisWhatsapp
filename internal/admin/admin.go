package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

type Config struct {
	User, PasswordHash, TOTPSecret, AllowedIPs, TrustedProxies string
}

type session struct {
	expires time.Time
	ip      netip.Addr
}
type attempts struct {
	count int
	until time.Time
}

type Server struct {
	db               *pgxpool.Pool
	user             string
	hash, secret     []byte
	allowed, proxies []netip.Prefix
	mu               sync.Mutex
	sessions         map[string]session
	attempts         map[netip.Addr]attempts
	lastStep         int64
}

func prefixes(raw string) ([]netip.Prefix, error) {
	var result []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			result = append(result, p.Masked())
			continue
		}
		ip, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("invalid_admin_ip")
		}
		result = append(result, netip.PrefixFrom(ip, ip.BitLen()))
	}
	return result, nil
}

// New leaves the panel disabled unless every authentication setting is present.
func New(db *pgxpool.Pool, c Config) (*Server, error) {
	s := &Server{db: db, user: c.User, sessions: map[string]session{}, attempts: map[netip.Addr]attempts{}}
	if c.User == "" && c.PasswordHash == "" && c.TOTPSecret == "" && c.AllowedIPs == "" && c.TrustedProxies == "" {
		return s, nil
	}
	var err error
	s.allowed, err = prefixes(c.AllowedIPs)
	if err != nil || len(s.allowed) == 0 {
		return nil, fmt.Errorf("invalid_admin_allowlist")
	}
	s.proxies, err = prefixes(c.TrustedProxies)
	if err != nil {
		return nil, err
	}
	s.hash = []byte(c.PasswordHash)
	if _, err = bcrypt.Cost(s.hash); err != nil || s.user == "" {
		return nil, fmt.Errorf("invalid_admin_credentials")
	}
	s.secret, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.TrimRight(strings.ToUpper(c.TOTPSecret), "="))
	if err != nil || len(s.secret) < 20 {
		return nil, fmt.Errorf("invalid_admin_totp")
	}
	return s, nil
}

func contains(list []netip.Prefix, ip netip.Addr) bool {
	for _, p := range list {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Server) clientIP(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	ip = ip.Unmap()
	if contains(s.proxies, ip) {
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		ip, err = netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1]))
		if err != nil {
			return netip.Addr{}
		}
		ip = ip.Unmap()
	}
	return ip
}

func code(secret []byte, step int64) string {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	_, _ = m.Write(b[:])
	sum := m.Sum(nil)
	o := sum[len(sum)-1] & 15
	n := binary.BigEndian.Uint32(sum[o:o+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

func sameOrigin(r *http.Request) bool {
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Host == r.Host && (u.Scheme == "https" || (u.Scheme == "http" && (r.Host == "localhost" || strings.HasPrefix(r.Host, "localhost:") || strings.HasPrefix(r.Host, "127.0.0.1:"))))
}

func (s *Server) authenticated(r *http.Request, ip netip.Addr) bool {
	c, err := r.Cookie("owafs_admin")
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.sessions[c.Value]
	if ok && (!time.Now().Before(v.expires) || v.ip != ip) {
		delete(s.sessions, c.Value)
		return false
	}
	return ok
}

func cookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	secure := true
	if r.Host == "localhost" || strings.HasPrefix(r.Host, "localhost:") || strings.HasPrefix(r.Host, "127.0.0.1:") {
		secure = false
	}
	http.SetCookie(w, &http.Cookie{Name: "owafs_admin", Value: value, Path: "/admin", MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
}

var page = template.Must(template.New("admin").Parse(`<!doctype html><html lang="id"><meta charset="utf-8"><title>OWAFS Admin</title><h1>Operasional gateway</h1>
{{if .}}<p>Ringkasan teknis</p><pre id="stats">{{.}}</pre><form method="post" action="/admin/logout"><button>Keluar</button></form>
{{else}}<form method="post" action="/admin/login"><p><label>Pengguna <input name="user" autocomplete="username" required></label></p><p><label>Sandi <input type="password" name="password" autocomplete="current-password" required></label></p><p><label>Kode MFA <input name="otp" inputmode="numeric" autocomplete="one-time-code" required></label></p><button>Masuk</button></form>{{end}}</html>`))

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ip := s.clientIP(r)
	if len(s.secret) == 0 || !ip.IsValid() || !contains(s.allowed, ip) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost && !sameOrigin(r) {
		http.Error(w, "Forbidden", 403)
		return
	}
	switch {
	case r.URL.Path == "/admin/login" && r.Method == http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		now := time.Now()
		s.mu.Lock()
		a := s.attempts[ip]
		if now.After(a.until) {
			a = attempts{until: now.Add(5 * time.Minute)}
		}
		a.count++
		if len(s.attempts) > 4096 {
			for k, v := range s.attempts {
				if now.After(v.until) {
					delete(s.attempts, k)
				}
			}
		}
		if len(s.attempts) > 4096 {
			s.mu.Unlock()
			http.Error(w, "Try later", 429)
			return
		}
		s.attempts[ip] = a
		if a.count > 5 {
			s.mu.Unlock()
			http.Error(w, "Try later", 429)
			return
		}
		step := now.Unix() / 30
		validStep := int64(0)
		for _, n := range []int64{step - 1, step, step + 1} {
			if subtle.ConstantTimeCompare([]byte(code(s.secret, n)), []byte(r.Form.Get("otp"))) == 1 && n > s.lastStep {
				validStep = n
			}
		}
		ok := subtle.ConstantTimeCompare([]byte(s.user), []byte(r.Form.Get("user"))) == 1 && bcrypt.CompareHashAndPassword(s.hash, []byte(r.Form.Get("password"))) == nil && validStep > 0
		if !ok {
			s.mu.Unlock()
			http.Error(w, "Login failed", 401)
			return
		}
		var token [32]byte
		if _, err := rand.Read(token[:]); err != nil {
			s.mu.Unlock()
			http.Error(w, "Unavailable", 503)
			return
		}
		for k, v := range s.sessions {
			if now.After(v.expires) {
				delete(s.sessions, k)
			}
		}
		if len(s.sessions) >= 200 {
			s.mu.Unlock()
			http.Error(w, "Try later", 429)
			return
		}
		value := base64.RawURLEncoding.EncodeToString(token[:])
		s.sessions[value] = session{now.Add(30 * time.Minute), ip}
		s.lastStep = validStep
		delete(s.attempts, ip)
		s.mu.Unlock()
		cookie(w, r, value, 1800)
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	case r.URL.Path == "/admin/logout" && r.Method == http.MethodPost:
		if c, err := r.Cookie("owafs_admin"); err == nil {
			s.mu.Lock()
			delete(s.sessions, c.Value)
			s.mu.Unlock()
		}
		cookie(w, r, "", -1)
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	case (r.URL.Path == "/admin" || r.URL.Path == "/admin/") && r.Method == http.MethodGet:
		if !s.authenticated(r, ip) {
			_ = page.Execute(w, nil)
			return
		}
		stats, err := s.stats(r)
		if err != nil {
			http.Error(w, "Unavailable", 503)
			return
		}
		b, _ := json.MarshalIndent(stats, "", "  ")
		_ = page.Execute(w, string(b))
	case r.URL.Path == "/admin/stats" && r.Method == http.MethodGet:
		if !s.authenticated(r, ip) {
			http.Error(w, "Unauthorized", 401)
			return
		}
		stats, err := s.stats(r)
		if err != nil {
			http.Error(w, "Unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(stats)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) stats(r *http.Request) (map[string]int64, error) {
	out := map[string]int64{"applications": 0, "active_accounts": 0, "connected_accounts": 0, "queued_messages": 0, "dead_webhooks": 0}
	apps, err := storage.New(s.db).ListApplications(r.Context())
	if err != nil {
		return nil, err
	}
	out["applications"] = int64(len(apps))
	for _, app := range apps {
		err = access.Scoped(r.Context(), s.db, app, func(tx pgx.Tx) error {
			var active, connected, queued, dead int64
			err := tx.QueryRow(r.Context(), "SELECT (SELECT count(*) FROM gateway.accounts WHERE application_id=$1 AND ownership_state='active'),(SELECT count(*) FROM gateway.accounts WHERE application_id=$1 AND connection_state='connected'),(SELECT count(*) FROM gateway.messages WHERE application_id=$1 AND status IN ('queued','scheduled','sending','unknown')),(SELECT count(*) FROM gateway.webhook_deliveries WHERE application_id=$1 AND state='dead')", app).Scan(&active, &connected, &queued, &dead)
			if err == nil {
				out["active_accounts"] += active
				out["connected_accounts"] += connected
				out["queued_messages"] += queued
				out["dead_webhooks"] += dead
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
