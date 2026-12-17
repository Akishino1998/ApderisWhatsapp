package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAuthenticatedSingleConnectionPool(t *testing.T) {
	host, key := os.Getenv("OWAFS_TEST_DB_ADDRESS"), os.Getenv("OWAFS_TEST_API_KEY")
	if host == "" || key == "" {
		t.Skip("isolated integration database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dsn := url.URL{Scheme: "postgres", Host: host, User: url.UserPassword("owafs_app", os.Getenv("OWAFS_APP_PASSWORD")), Path: "/owafs", RawQuery: "sslmode=disable"}
	cfg, err := pgxpool.ParseConfig(dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(New(slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context) error { return nil }, db, nil))
	defer server.Close()
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			method, path, body := http.MethodGet, "/v1/application", ""
			if i%2 == 0 {
				method, path, body = http.MethodPut, "/v1/webhook-config", `{"url":""}`
			}
			req, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(body))
			if err != nil {
				t.Error(err)
				return
			}
			req.Header.Set("X-API-Key", key)
			if body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			res, err := server.Client().Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Errorf("%s %s: %d", method, path, res.StatusCode)
			}
		}(i)
	}
	wg.Wait()
}
