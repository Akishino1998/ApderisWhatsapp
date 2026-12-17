package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

func readBody(r *http.Request, out any) error {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return errInput
	}
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16384))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return errInput
	}
	return nil
}

func configureBrowser(db *pgxpool.Pool) tenantAction {
	return func(r *http.Request, _ *storage.Queries, app pgtype.UUID) (any, error) {
		var body struct {
			PublicKey        string   `json:"public_key"`
			Origins          []string `json:"origins"`
			IntrospectionURL string   `json:"introspection_url"`
		}
		if err := readBody(r, &body); err != nil {
			return nil, err
		}
		if err := access.Configure(r.Context(), db, app, body.PublicKey, body.Origins, body.IntrospectionURL); err != nil {
			return nil, err
		}
		return map[string]string{"status": "saved"}, nil
	}
}

func revokeAccess(db *pgxpool.Pool) tenantAction {
	return func(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
		var tenant pgtype.UUID
		if tenant.Scan(chi.URLParam(r, "tenant")) != nil {
			return nil, errInput
		}
		if err := access.Scoped(r.Context(), db, app, func(tx pgx.Tx) error {
			_, err := storage.New(tx).GetTenant(r.Context(), storage.GetTenantParams{ApplicationID: app, ID: tenant})
			return err
		}); err != nil {
			return nil, err
		}
		var body struct {
			User    string `json:"user_ref"`
			Version int64  `json:"min_version"`
		}
		if err := readBody(r, &body); err != nil {
			return nil, err
		}
		if err := access.Revoke(r.Context(), db, app, tenant, body.User, body.Version); err != nil {
			return nil, err
		}
		return map[string]string{"status": "saved"}, nil
	}
}

type userAction func(http.ResponseWriter, *http.Request, access.Claims)

func browser(db *pgxpool.Pool, permission string, next userAction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Values("Authorization")
		if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") {
			apiFailure(w, 401, "invalid_token")
			return
		}
		claims, err := access.Verify(r.Context(), db, strings.TrimPrefix(auth[0], "Bearer "))
		if err != nil {
			if errors.Is(err, access.ErrDenied) {
				apiFailure(w, 401, "invalid_token")
			} else {
				apiFailure(w, 503, "database_unavailable")
			}
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && !sameOriginRequest(r) && !access.OriginFor(r.Context(), db, claims, origin) {
			apiFailure(w, 403, "origin_denied")
			return
		}
		if account := chi.URLParam(r, "account"); account != "" && account != claims.Account {
			apiFailure(w, 404, "account_not_found")
			return
		}
		if permission != "" && !claims.Has(permission) {
			apiFailure(w, 403, "permission_denied")
			return
		}
		next(w, r, claims)
	}
}

func apiFailure(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"code": code, "request_id": w.Header().Get("X-Request-ID")})
}

func issueTicket(db *pgxpool.Pool) userAction {
	return func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		if !c.Has("whatsapp.view") && !c.Has("whatsapp.manage") {
			apiFailure(w, 403, "permission_denied")
			return
		}
		ticket, err := access.Ticket(r.Context(), db, c)
		if err != nil {
			apiFailure(w, 503, "ticket_unavailable")
			return
		}
		writeJSON(w, 201, map[string]string{"ticket": ticket})
	}
}
