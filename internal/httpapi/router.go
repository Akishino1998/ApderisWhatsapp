package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	apidocs "whatsapp.apderis.com/gateway/docs/api"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/chat"
	"whatsapp.apderis.com/gateway/internal/storage"
	"whatsapp.apderis.com/gateway/internal/whatsapp"
)

func New(log *slog.Logger, check func(context.Context) error, db *pgxpool.Pool, pairings *whatsapp.Pairings, sessions ...*whatsapp.Sessions) http.Handler {
	var manager *whatsapp.Sessions
	if len(sessions) > 0 {
		manager = sessions[0]
	}
	return NewWithChat(log, check, db, pairings, manager, &chat.Store{DB: db})
}

func NewWithChat(log *slog.Logger, check func(context.Context) error, db *pgxpool.Pool, pairings *whatsapp.Pairings, manager *whatsapp.Sessions, chats *chat.Store) http.Handler {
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
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			origin := req.Header.Get("Origin")
			path := req.URL.Path
			if origin != "" && (strings.HasPrefix(path, "/v1/accounts/") || path == "/v1/realtime/tickets") {
				w.Header().Add("Vary", "Origin")
				if !sameOriginRequest(req) && !access.AllowedOrigin(req.Context(), db, origin) {
					apiFailure(w, 403, "origin_denied")
					return
				}
				w.Header().Set("Access-Control-Allow-Origin", origin)
				if req.Method == http.MethodOptions {
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
					w.Header().Set("Access-Control-Max-Age", "60")
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		status(w, http.StatusOK, "ok")
	})
	docs := apidocs.Handler()
	r.Handle("/docs", docs)
	r.Handle("/docs/*", docs)
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if check(ctx) != nil {
			status(w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		status(w, http.StatusOK, "ready")
	})
	r.Put("/v1/tenants/by-external-id/{external_id}", authenticated(db, upsertTenant))
	r.Get("/v1/application", authenticated(db, func(_ *http.Request, _ *storage.Queries, app pgtype.UUID) (any, error) {
		return map[string]string{"application_id": app.String()}, nil
	}))
	r.Get("/v1/tenants/{tenant}", authenticated(db, getTenant))
	r.Put("/v1/tenants/{tenant}/entitlements", authenticated(db, setEntitlement))
	r.Put("/v1/tenants/{tenant}/account-selection", authenticated(db, selectAccounts))
	r.Put("/v1/browser-config", authenticatedDetached(db, configureBrowser(db)))
	r.Put("/v1/webhook-config", authenticatedDetached(db, configureWebhook(db)))
	r.Put("/v1/dispatch-config", authenticatedDetached(db, dispatchConfig(db)))
	r.Post("/v1/tenants/{tenant}/accounts/{account}/notifications", authenticatedDetached(db, queueDispatch(chats)))
	r.Get("/v1/tenants/{tenant}/accounts/{account}/conversations/{conversation}/identity", authenticated(db, conversationIdentity()))
	r.Post("/v1/webhook-deliveries/{event}/retry", authenticatedDetached(db, retryWebhook(db)))
	r.Post("/v1/tenants/{tenant}/revocations", authenticatedDetached(db, revokeAccess(db)))
	r.Post("/v1/tenants/{tenant}/accounts", authenticated(db, reserveAccount))
	r.Get("/v1/tenants/{tenant}/accounts", authenticated(db, listAccounts))
	r.Post("/v1/tenants/{tenant}/accounts/{account}/pairings", authenticated(db, startPairing(pairings)))
	r.Get("/v1/tenants/{tenant}/accounts/{account}/pairings/{pairing}", authenticated(db, getPairing(pairings)))
	r.Post("/v1/tenants/{tenant}/accounts/{account}/disconnect", authenticated(db, logoutAccount(manager)))
	chatRoutes(r, db, chats)
	mediaRoutes(r, db, chats, manager)
	return r
}

// Fetch metadata identifies browser requests made by the gateway's own UI.
// Host matching also protects deployments behind a TLS-terminating proxy.
func sameOriginRequest(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		return false
	}
	origin, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && (origin.Scheme == "http" || origin.Scheme == "https") &&
		origin.Host != "" && strings.EqualFold(origin.Host, r.Host) &&
		origin.User == nil && origin.Path == "" && origin.RawQuery == "" && origin.Fragment == ""
}

func status(w http.ResponseWriter, code int, value string) {
	writeJSON(w, code, map[string]string{"status": value})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(value)
}
