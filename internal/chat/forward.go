package chat

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"whatsapp.apderis.com/gateway/internal/access"
)

// forwardText restricts forwarding to visible, ordinary text in this account.
func forwardText(ctx context.Context, tx pgx.Tx, n Scope, id string, groupAllowed bool) (string, int64, error) {
	var body string
	var revision int64
	err := tx.QueryRow(ctx, `SELECT m.body,m.revision FROM gateway.messages m
		JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id
		AND v.account_id=m.account_id AND v.id=m.conversation_id
		WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND m.id=$4
		AND m.content_kind='text' AND m.status IN ('sent','received') AND (NOT v.is_group OR $5)`,
		n.App, n.Tenant, n.Account, id, groupAllowed).Scan(&body, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, ErrNotFound
	}
	return body, revision, err
}

func (s *Store) refreshForward(ctx context.Context, j *Job) error {
	return access.Scoped(ctx, s.DB, j.Scope.App, func(tx pgx.Tx) error {
		body, revision, err := forwardText(ctx, tx, j.Scope, j.ForwardFrom, j.Authorization.Has("whatsapp.group"))
		if err != nil {
			return err
		}
		if revision != j.ForwardRevision {
			return ErrConflict
		}
		j.Body = body
		return nil
	})
}
