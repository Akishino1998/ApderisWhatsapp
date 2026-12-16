package httpapi

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/storage"
	"whatsapp.apderis.com/gateway/internal/whatsapp"
)

// The backend must verify the actor's account-management permission.
func logoutAccount(sessions *whatsapp.Sessions) tenantAction {
	return func(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
		actors := r.Header.Values("X-Requested-By")
		if len(actors) != 1 {
			return nil, errInput
		}
		scope, err := pairingScope(r, app, actors[0])
		if err != nil {
			return nil, errInput
		}
		row, err := q.GetAccount(r.Context(), storage.GetAccountParams{ApplicationID: app, TenantID: scope.Tenant, ID: scope.Account})
		if err != nil {
			return nil, err
		}
		if row.OwnershipState != "active" {
			return nil, whatsapp.ErrPairConflict
		}
		if sessions == nil {
			return nil, whatsapp.ErrSessionUnavailable
		}
		if err := sessions.Logout(r.Context(), whatsapp.SessionScope{App: app, Tenant: scope.Tenant, Account: scope.Account}); err != nil {
			return nil, err
		}
		return map[string]string{"state": "logged_out"}, nil
	}
}
