package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/storage"
	"whatsapp.apderis.com/gateway/internal/whatsapp"
)

type tenant struct {
	ID         pgtype.UUID `json:"tenant_id"`
	ExternalID string      `json:"external_id"`
	Name       string      `json:"name"`
}

type tenantAction func(*http.Request, *storage.Queries, pgtype.UUID) (any, error)
type acceptedResponse struct{ Value any }

var (
	errKey      = errors.New("invalid_api_key")
	errInput    = errors.New("invalid_request")
	errConflict = errors.New("version_conflict")
)

func authenticated(db *pgxpool.Pool, action tenantAction) http.HandlerFunc {
	return authenticatedMode(db, action, false)
}

func authenticatedDetached(db *pgxpool.Pool, action tenantAction) http.HandlerFunc {
	return authenticatedMode(db, action, true)
}

func authenticatedMode(db *pgxpool.Pool, action tenantAction, detached bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fail := func(code int, reason string) {
			writeJSON(w, code, map[string]string{"code": reason, "request_id": w.Header().Get("X-Request-ID")})
		}
		keys := r.Header.Values("X-API-Key")
		if len(keys) != 1 || keys[0] == "" {
			fail(401, errKey.Error())
			return
		}
		hash := sha256.Sum256([]byte(keys[0]))
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		var result any
		app, err := storage.New(db).Authenticate(ctx, hash[:])
		if errors.Is(err, pgx.ErrNoRows) {
			err = errKey
		} else if err == nil {
			if detached {
				result, err = action(r.WithContext(ctx), nil, app)
			} else {
				err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
					q := storage.New(tx)
					if err := q.SetScope(ctx, app.String()); err != nil {
						return err
					}
					var actionErr error
					result, actionErr = action(r.WithContext(ctx), q, app)
					return actionErr
				})
			}
		}
		switch {
		case err == nil:
			if created, ok := result.(createdResponse); ok {
				writeJSON(w, http.StatusCreated, created.Value)
			} else if accepted, ok := result.(acceptedResponse); ok {
				writeJSON(w, http.StatusAccepted, accepted.Value)
			} else {
				writeJSON(w, http.StatusOK, result)
			}
		case errors.Is(err, errKey):
			fail(401, errKey.Error())
		case errors.Is(err, errInput):
			fail(422, errInput.Error())
		case errors.Is(err, access.ErrInput):
			fail(422, err.Error())
		case errors.Is(err, errConflict):
			fail(409, errConflict.Error())
		case errors.Is(err, account.ErrQuota), errors.Is(err, account.ErrRequestConflict), errors.Is(err, account.ErrExpired):
			fail(http.StatusConflict, err.Error())
		case errors.Is(err, account.ErrSelection):
			fail(http.StatusConflict, err.Error())
		case errors.Is(err, whatsapp.ErrPairInput):
			fail(http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, whatsapp.ErrPairNotFound):
			fail(http.StatusNotFound, err.Error())
		case errors.Is(err, whatsapp.ErrPairConflict):
			fail(http.StatusConflict, err.Error())
		case errors.Is(err, whatsapp.ErrPairBusy):
			fail(http.StatusServiceUnavailable, err.Error())
		case errors.Is(err, whatsapp.ErrSessionUnavailable):
			fail(http.StatusServiceUnavailable, err.Error())
		case errors.Is(err, pgx.ErrNoRows):
			fail(404, "tenant_not_found")
		default:
			fail(503, "database_unavailable")
		}
	}
}

func getTenant(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "tenant")) != nil {
		return tenant{}, errInput
	}
	row, err := q.GetTenant(r.Context(), storage.GetTenantParams{ApplicationID: app, ID: id})
	return tenant{row.ID, row.ExternalID, row.Name}, err
}

func validText(s string) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= 255 && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}

func upsertTenant(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
	external := chi.URLParam(r, "external_id")
	// Chi routes on RawPath when the client escapes a path segment.
	if r.URL.RawPath != "" {
		decoded, err := url.PathUnescape(external)
		if err != nil {
			return tenant{}, errInput
		}
		external = decoded
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || !validText(external) {
		return tenant{}, errInput
	}
	var input map[string]string
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8192))
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || len(input) != 1 || !validText(input["name"]) {
		return tenant{}, errInput
	}
	row, err := q.UpsertTenant(r.Context(), storage.UpsertTenantParams{
		ApplicationID: app, ExternalID: external, Name: input["name"],
	})
	return tenant{row.ID, row.ExternalID, row.Name}, err
}
