package securityheaders

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWrap(t *testing.T) {
	handler := Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/docs" {
			w.Header().Set("Content-Security-Policy", "script-src 'self'")
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	for _, target := range []string{"http://example.test/", "https://example.test/docs"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		for name, want := range map[string]string{
			"X-Frame-Options": "SAMEORIGIN", "Referrer-Policy": "no-referrer",
			"Permissions-Policy":     "camera=(), microphone=(), geolocation=()",
			"X-Content-Type-Options": "nosniff",
		} {
			if got := w.Header().Get(name); got != want {
				t.Errorf("%s: got %q, want %q", name, got, want)
			}
		}
		if target == "https://example.test/docs" {
			if w.Header().Get("Strict-Transport-Security") != "max-age=31536000; includeSubDomains" || w.Header().Get("Content-Security-Policy") != "script-src 'self'" {
				t.Error("HTTPS HSTS or custom CSP missing")
			}
		} else if w.Header().Get("Strict-Transport-Security") != "" || w.Header().Get("Content-Security-Policy") == "" {
			t.Error("unexpected HTTP security headers")
		}
	}
}
