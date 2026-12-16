package httpapi

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/storage"
)

func selectAccounts(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
	var tenant pgtype.UUID
	if tenant.Scan(chi.URLParam(r, "tenant")) != nil {
		return nil, errInput
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return nil, errInput
	}
	var body struct {
		Version  int64    `json:"version"`
		Actor    string   `json:"requested_by"`
		Accounts []string `json:"account_ids"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16384))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&body) != nil || decoder.Decode(new(any)) != io.EOF || !validText(body.Actor) ||
		body.Version < 1 || len(body.Accounts) == 0 || len(body.Accounts) > 1000 {
		return nil, errInput
	}
	ids := make([]pgtype.UUID, len(body.Accounts))
	for i, raw := range body.Accounts {
		if ids[i].Scan(raw) != nil {
			return nil, errInput
		}
	}
	if err := account.SelectAccounts(r.Context(), q, app, tenant, body.Version, body.Actor, ids); err != nil {
		return nil, err
	}
	return map[string]string{"status": "saved"}, nil
}
