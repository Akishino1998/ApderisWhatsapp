package callback

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func TestPublicAddresses(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.0.1", "fc00::1", "fe80::1", "2002:7f00:1::", "64:ff9b::7f00:1"} {
		if public(netip.MustParseAddr(raw)) {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !public(netip.MustParseAddr(raw)) {
			t.Errorf("rejected %s", raw)
		}
	}
}

func TestCallbackPolicy(t *testing.T) {
	Configure("example.com:443,127.0.0.1:443", "localhost:8080")
	defer configured.Store(nil)
	for raw, want := range map[string]bool{
		"https://example.com/hook": true, "https://example.com:444/hook": false,
		"http://example.com/hook": false, "http://localhost:8080/hook": true,
		"https://example.com@localhost/hook": false, "https://example.com/hook?x=1": false,
	} {
		if Valid(raw) != want {
			t.Errorf("%s: want %v", raw, want)
		}
	}
	req, _ := http.NewRequestWithContext(context.Background(), "POST", "https://127.0.0.1/hook", nil)
	if resp, err := Client(time.Second).Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("private IP allowed")
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	Configure("", u.Host)
	defer configured.Store(nil)
	resp, err := Client(time.Second).Get(srv.URL + "/hook")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatal(resp.StatusCode)
	}
}

func TestDNSRebindingAndMixedAnswersDenied(t *testing.T) {
	Configure("example.com:443", "")
	defer configured.Store(nil)
	answers := [][]netip.Addr{
		{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("127.0.0.1")},
		{netip.MustParseAddr("::ffff:169.254.169.254")},
	}
	client := newClient(time.Second, func(context.Context, string, string) ([]netip.Addr, error) {
		answer := answers[0]
		answers = answers[1:]
		return answer, nil
	})
	for i := 0; i < 2; i++ {
		resp, err := client.Get("https://example.com/hook")
		if err == nil {
			resp.Body.Close()
			t.Fatal("unsafe DNS answer accepted")
		}
	}
	if len(answers) != 0 {
		t.Fatal("DNS was not checked for each connection")
	}
}
