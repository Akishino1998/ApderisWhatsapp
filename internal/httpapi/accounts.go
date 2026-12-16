package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/storage"
)

func listAccounts(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
	var tenant pgtype.UUID
	if tenant.Scan(chi.URLParam(r, "tenant")) != nil {
		return nil, errInput
	}
	if _, err := q.GetTenant(r.Context(), storage.GetTenantParams{ApplicationID: app, ID: tenant}); err != nil {
		return nil, err
	}
	rows, err := q.ListTenantAccounts(r.Context(), storage.ListTenantAccountsParams{ApplicationID: app, TenantID: tenant})
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []storage.ListTenantAccountsRow{}
	}
	return rows, nil
}

type createdResponse struct{ Value any }

func reserveAccount(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
	var tenant pgtype.UUID
	if tenant.Scan(chi.URLParam(r, "tenant")) != nil {
		return nil, errInput
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || len(keys[0]) < 1 || len(keys[0]) > 128 {
		return nil, errInput
	}
	for _, c := range keys[0] {
		if c < 33 || c > 126 {
			return nil, errInput
		}
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return nil, errInput
	}
	var body struct {
		RequestedBy string `json:"requested_by"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&body) != nil || decoder.Decode(new(any)) != io.EOF || !validText(body.RequestedBy) {
		return nil, errInput
	}
	hash := sha256.Sum256([]byte(keys[0]))
	reserved, err := account.Reserve(r.Context(), q, app, tenant, hash[:], body.RequestedBy)
	if err != nil {
		return nil, err
	}
	return createdResponse{Value: struct {
		ID       pgtype.UUID `json:"account_id"`
		TenantID pgtype.UUID `json:"tenant_id"`
		State    string      `json:"state"`
		Until    time.Time   `json:"reserved_until"`
	}{reserved.ID, reserved.TenantID, reserved.State, reserved.Until.UTC()}}, nil
}
