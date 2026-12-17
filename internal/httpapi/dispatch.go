package httpapi

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/chat"
	"whatsapp.apderis.com/gateway/internal/storage"
)

var directPhoneJID = regexp.MustCompile(`^([1-9][0-9]{1,14})@s\.whatsapp\.net$`)

func verifiedPhone(jid string, group bool) string {
	if match := directPhoneJID.FindStringSubmatch(jid); !group && len(match) == 2 {
		return "+" + match[1]
	}
	return ""
}

// conversationIdentity exposes only a direct WhatsApp phone identity to its application.
func conversationIdentity() tenantAction {
	return func(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
		var tenant, account pgtype.UUID
		if tenant.Scan(chi.URLParam(r, "tenant")) != nil || account.Scan(chi.URLParam(r, "account")) != nil {
			return nil, errInput
		}
		conversation := chi.URLParam(r, "conversation")
		var id pgtype.UUID
		if id.Scan(conversation) != nil {
			return nil, errInput
		}
		record, err := q.GetConversationIdentity(r.Context(), storage.GetConversationIdentityParams{
			ApplicationID: app, TenantID: tenant, AccountID: account, ID: id,
		})
		if err != nil {
			return nil, err
		}
		return map[string]string{"phone_e164": verifiedPhone(record.ChatJid, record.IsGroup)}, nil
	}
}

func dispatchConfig(db *pgxpool.Pool) tenantAction {
	return func(r *http.Request, _ *storage.Queries, app pgtype.UUID) (any, error) {
		var body struct {
			URL string `json:"authorization_url"`
		}
		if readBody(r, &body) != nil {
			return nil, errInput
		}
		err := chat.ConfigureDispatch(r.Context(), db, app, body.URL)
		if errors.Is(err, chat.ErrInput) {
			return nil, errInput
		}
		return map[string]string{"status": "saved"}, err
	}
}

func queueDispatch(store *chat.Store) tenantAction {
	return func(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
		n := chat.Scope{App: app}
		if n.Tenant.Scan(chi.URLParam(r, "tenant")) != nil || n.Account.Scan(chi.URLParam(r, "account")) != nil {
			return nil, errInput
		}
		if err := access.Scoped(r.Context(), store.DB, app, func(tx pgx.Tx) error {
			_, err := storage.New(tx).GetTenant(r.Context(), storage.GetTenantParams{ApplicationID: app, ID: n.Tenant})
			return err
		}); err != nil {
			return nil, err
		}
		var body chat.Dispatch
		if readBody(r, &body) != nil {
			return nil, errInput
		}
		id, err := store.QueueDispatch(r.Context(), n, body)
		switch {
		case errors.Is(err, chat.ErrInput):
			return nil, errInput
		case errors.Is(err, chat.ErrConflict):
			return nil, errConflict
		case errors.Is(err, chat.ErrNotFound):
			return nil, pgx.ErrNoRows
		case err != nil:
			return nil, err
		}
		return acceptedResponse{map[string]string{"message_id": id}}, nil
	}
}
