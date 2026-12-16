package httpapi

import (
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"whatsapp.apderis.com/gateway/internal/storage"
	"whatsapp.apderis.com/gateway/internal/webhook"
)

func configureWebhook(db *pgxpool.Pool) tenantAction {
	return func(r *http.Request, _ *storage.Queries, app pgtype.UUID) (any, error) {
		var body struct {
			URL string `json:"url"`
		}
		if err := readBody(r, &body); err != nil {
			return nil, err
		}
		id, err := webhook.Configure(r.Context(), db, app, body.URL)
		if err == webhook.ErrInput {
			return nil, errInput
		}
		return map[string]string{"endpoint_id": id}, err
	}
}

func retryWebhook(db *pgxpool.Pool) tenantAction {
	return func(r *http.Request, _ *storage.Queries, app pgtype.UUID) (any, error) {
		id := chi.URLParam(r, "event")
		if _, err := uuid.Parse(id); err != nil {
			return nil, errInput
		}
		changed, err := webhook.Retry(r.Context(), db, app, id)
		if err != nil {
			return nil, err
		}
		if !changed {
			return nil, errConflict
		}
		return map[string]string{"status": "queued"}, nil
	}
}
