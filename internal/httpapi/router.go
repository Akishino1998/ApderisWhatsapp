package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func New(log *slog.Logger, check func(context.Context) error) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			started := time.Now()
			id := rand.Text()
			w.Header().Set("X-Request-ID", id)
			response := middleware.NewWrapResponseWriter(w, req.ProtoMajor)
			next.ServeHTTP(response, req)
			// Never record raw URLs, headers or bodies.
			log.Info("http_request", "request_id", id, "route", chi.RouteContext(req.Context()).RoutePattern(), "status", response.Status(), "duration_ms", time.Since(started).Milliseconds())
		})
	})
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		status(w, http.StatusOK, "ok")
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if check(ctx) != nil {
			status(w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		status(w, http.StatusOK, "ready")
	})
	return r
}

func status(w http.ResponseWriter, code int, value string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"status": value})
}
