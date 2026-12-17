package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"whatsapp.apderis.com/gateway/internal/httpapi"
)

func TestProbes(t *testing.T) {
	var logs bytes.Buffer
	calls := 0
	var failure error
	handler := httpapi.New(slog.New(slog.NewJSONHandler(&logs, nil)), func(ctx context.Context) error {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Error("missing deadline")
		}
		return failure
	}, nil, nil)
	for _, tc := range []struct {
		path         string
		code, checks int
		status       string
		offline      bool
	}{
		{"/healthz", 200, 0, "ok", true},
		{"/readyz", 503, 1, "unavailable", true},
		{"/readyz", 200, 2, "ready", false},
	} {
		failure = nil
		if tc.offline {
			failure = errors.New("secret-error")
		}
		req := httptest.NewRequest(http.MethodGet, tc.path+"?token=secret-query", nil)
		req.Header.Set("Authorization", "Bearer secret-auth")
		req.Header.Set("X-Request-ID", "secret-id")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if calls != tc.checks || w.Code != tc.code || w.Body.String() != `{"status":"`+tc.status+`"}`+"\n" || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s, %d checks", tc.path, w.Code, w.Body, calls)
		}
		var entry struct {
			ID     string `json:"request_id"`
			Status int
			Route  string
		}
		if strings.Contains(logs.String(), "secret") || json.Unmarshal(logs.Bytes(), &entry) != nil || entry.ID == "" || entry.ID != w.Header().Get("X-Request-ID") || entry.Status != tc.code || entry.Route != tc.path {
			t.Fatalf("unexpected log: %s", logs.String())
		}
		logs.Reset()
	}
}

func TestUnmatchedPathIsNotLogged(t *testing.T) {
	var logs bytes.Buffer
	handler := httpapi.New(slog.New(slog.NewJSONHandler(&logs, nil)), nil, nil, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/secret-number", nil))
	if w.Code != 404 || strings.Contains(logs.String(), "secret-number") {
		t.Fatal(w.Code, logs.String())
	}
}

func TestDocumentationIsServedLocally(t *testing.T) {
	var logs bytes.Buffer
	handler := httpapi.New(slog.New(slog.NewJSONHandler(&logs, nil)), nil, nil, nil)
	for _, tc := range []struct {
		path, contentType, contains string
	}{
		{"/docs", "text/html", "WhatsApp Gateway"},
		{"/docs/openapi.json", "application/json", "\"openapi\": \"3.0.3\""},
		{"/docs/assets/swagger-ui-bundle.js", "text/javascript", "SwaggerUIBundle"},
		{"/docs/assets/swagger-ui.css", "text/css", ".swagger-ui"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.contentType) ||
			!strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%s: status %d, content type %q", tc.path, w.Code, w.Header().Get("Content-Type"))
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/docs/assets/unknown", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("unknown asset: %d", w.Code)
	}
}

func TestTenantRejectsMissingOrAmbiguousKeyBeforeDatabaseAccess(t *testing.T) {
	for _, keys := range [][]string{nil, {""}, {"first", "second"}} {
		var logs bytes.Buffer
		handler := httpapi.New(slog.New(slog.NewJSONHandler(&logs, nil)), nil, nil, nil)
		req := httptest.NewRequest(http.MethodPut, "/v1/tenants/by-external-id/private-id", nil)
		for _, key := range keys {
			req.Header.Add("X-API-Key", key)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var problem struct {
			Code string
			ID   string `json:"request_id"`
		}
		if w.Code != http.StatusUnauthorized || json.Unmarshal(w.Body.Bytes(), &problem) != nil ||
			problem.Code != "invalid_api_key" || problem.ID == "" || problem.ID != w.Header().Get("X-Request-ID") {
			t.Fatalf("unexpected auth response: %d %s", w.Code, w.Body)
		}
		if strings.Contains(logs.String(), "private-id") || strings.Contains(logs.String(), "first") {
			t.Fatal("tenant or credential leaked to logs")
		}
	}
}
