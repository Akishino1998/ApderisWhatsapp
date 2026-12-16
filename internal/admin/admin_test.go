package admin

import (
	"encoding/base32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestTOTPAndAdminBoundary(t *testing.T) {
	secret := []byte("12345678901234567890")
	if got := code(secret, 59/30); got != "287082" {
		t.Fatalf("TOTP: %s", got)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(nil, Config{User: "operator", PasswordHash: string(hash), TOTPSecret: base32.StdEncoding.EncodeToString(secret), AllowedIPs: "192.0.2.1", TrustedProxies: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"user": {"operator"}, "password": {"test-password"}, "otp": {code(secret, time.Now().Unix()/30)}}
	request := func(origin, remote, forward string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/admin/login", strings.NewReader(form.Encode()))
		r.RemoteAddr = remote
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Forwarded-For", forward)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := request("https://evil.test", "192.0.2.1:1234", ""); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request("https://example.test", "192.0.2.2:1234", "192.0.2.1"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	w := request("https://example.test", "127.0.0.1:1234", "198.51.100.9, 192.0.2.1")
	if w.Code != 303 || len(w.Result().Cookies()) != 1 {
		t.Fatal(w.Code)
	}
	if w := request("https://example.test", "192.0.2.1:1234", ""); w.Code != 401 {
		t.Fatal("replayed OTP", w.Code)
	}
	r := httptest.NewRequest(http.MethodGet, "https://example.test/admin/stats", nil)
	r.RemoteAddr = "192.0.2.1:1234"
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
