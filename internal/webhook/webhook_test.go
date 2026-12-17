package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestDeliverySignsEachAttempt(t *testing.T) {
	key := []byte("application-key-hash")
	body := []byte(`{"event_id":"event-1"}`)
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		raw, _ := io.ReadAll(r.Body)
		if string(raw) != string(body) || r.Header.Get("X-OWAFS-Endpoint") != "endpoint-1" {
			t.Error("event changed")
		}
		derived := hmac.New(sha256.New, key)
		_, _ = derived.Write([]byte("webhook:endpoint-1"))
		mac := hmac.New(sha256.New, derived.Sum(nil))
		_, _ = mac.Write([]byte(r.Header.Get("X-OWAFS-Timestamp") + "."))
		_, _ = mac.Write(raw)
		if !hmac.Equal([]byte(r.Header.Get("X-OWAFS-Signature")), []byte("v1="+hex.EncodeToString(mac.Sum(nil)))) {
			t.Error("invalid signature")
		}
		if attempts == 1 {
			w.WriteHeader(503)
		} else {
			w.WriteHeader(202)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	t.Setenv("OWAFS_CALLBACK_INTERNAL_HOSTS", u.Host)
	d := &delivery{endpoint: "endpoint-1", url: srv.URL + "/hook", key: key, body: body}
	if code := deliver(context.Background(), d); code != 503 {
		t.Fatal(code)
	}
	if code := deliver(context.Background(), d); code != 202 {
		t.Fatal(code)
	}
}
