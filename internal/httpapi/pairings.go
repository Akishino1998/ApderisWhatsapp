package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/storage"
	"whatsapp.apderis.com/gateway/internal/whatsapp"
)

func pairingScope(r *http.Request, app pgtype.UUID, actor string) (whatsapp.PairScope, error) {
	var tenant, account pgtype.UUID
	if tenant.Scan(chi.URLParam(r, "tenant")) != nil || account.Scan(chi.URLParam(r, "account")) != nil || !validText(actor) {
		return whatsapp.PairScope{}, whatsapp.ErrPairInput
	}
	return whatsapp.PairScope{App: app, Tenant: tenant, Account: account, Actor: actor}, nil
}

func startPairing(pairings *whatsapp.Pairings) tenantAction {
	return func(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) != 1 || len(keys[0]) < 1 || len(keys[0]) > 128 {
			return nil, whatsapp.ErrPairInput
		}
		for _, c := range keys[0] {
			if c < 33 || c > 126 {
				return nil, whatsapp.ErrPairInput
			}
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			return nil, whatsapp.ErrPairInput
		}
		var body struct {
			RequestedBy string `json:"requested_by"`
			Method      string `json:"method"`
			Phone       string `json:"phone,omitempty"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&body) != nil || decoder.Decode(new(any)) != io.EOF {
			return nil, whatsapp.ErrPairInput
		}
		scope, err := pairingScope(r, app, body.RequestedBy)
		if err != nil {
			return nil, err
		}
		reservation, err := q.GetPairableAccount(r.Context(), storage.GetPairableAccountParams{
			ApplicationID: app, TenantID: scope.Tenant, ID: scope.Account,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, whatsapp.ErrPairNotFound
		}
		if err != nil {
			return nil, err
		}
		if reservation.OwnershipState == "reserved" && reservation.ReservedBy != scope.Actor {
			return nil, whatsapp.ErrPairNotFound
		}
		if pairings == nil {
			return nil, whatsapp.ErrPairBusy
		}
		hash := sha256.Sum256([]byte(keys[0]))
		until := time.Now().Add(150 * time.Second)
		if reservation.ReservedUntil.Valid {
			until = reservation.ReservedUntil.Time
		}
		result, err := pairings.Start(scope, hex.EncodeToString(hash[:]), whatsapp.PairOptions{Method: body.Method, Phone: body.Phone}, until)
		if err != nil {
			return nil, err
		}
		return acceptedResponse{Value: struct {
			ID        string `json:"pairing_id"`
			ExpiresAt any    `json:"expires_at"`
		}{result.ID, result.ExpiresAt}}, nil
	}
}

func getPairing(pairings *whatsapp.Pairings) tenantAction {
	return func(r *http.Request, _ *storage.Queries, app pgtype.UUID) (any, error) {
		actors := r.Header.Values("X-Requested-By")
		if len(actors) != 1 {
			return nil, whatsapp.ErrPairInput
		}
		scope, err := pairingScope(r, app, actors[0])
		if err != nil {
			return nil, err
		}
		if pairings == nil {
			return nil, whatsapp.ErrPairBusy
		}
		return pairings.Get(scope, chi.URLParam(r, "pairing"))
	}
}
