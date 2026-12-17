package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestSameOriginRequest(t *testing.T) {
	for _, tc := range []struct {
		origin, site string
		want         bool
	}{
		{"http://gateway.test", "same-origin", true},
		{"https://gateway.test", "same-origin", true}, // TLS may terminate at a proxy.
		{"https://other.test", "same-origin", false},
		{"http://gateway.test", "cross-site", false},
		{"http://gateway.test", "", false},
		{"null", "same-origin", false},
		{"http://gateway.test/path", "same-origin", false},
	} {
		req := httptest.NewRequest("POST", "http://gateway.test/v1/accounts/test/messages", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		if got := sameOriginRequest(req); got != tc.want {
			t.Errorf("origin %q site %q: got %v", tc.origin, tc.site, got)
		}
	}
}
