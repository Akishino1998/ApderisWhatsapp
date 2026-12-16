package chat

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"whatsapp.apderis.com/gateway/internal/access"
)

// Receipt records monotonic delivery/read acknowledgements per recipient.
func (s *Store) Receipt(ctx context.Context, n Scope, e *events.Receipt) error {
	if e == nil || len(e.MessageIDs) == 0 {
		return nil
	}
	rank := 0
	switch e.Type {
	case types.ReceiptTypeDelivered:
		rank = 1
	case types.ReceiptTypeRead:
		rank = 2
	default:
		return nil
	}
	chat := e.Chat.ToNonAD().String()
	recipient := e.Sender.ToNonAD().String()
	if recipient == "" {
		recipient = chat
	}
	at := e.Timestamp
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return access.Scoped(ctx, s.DB, n.App, func(tx pgx.Tx) error {
		for _, waid := range e.MessageIDs {
			var id, conv string
			var group bool
			err := tx.QueryRow(ctx, "SELECT m.id::text,m.conversation_id::text,c.is_group FROM gateway.messages m JOIN gateway.conversations c ON c.application_id=m.application_id AND c.tenant_id=m.tenant_id AND c.account_id=m.account_id AND c.id=m.conversation_id WHERE m.application_id=$1 AND m.tenant_id=$2 AND m.account_id=$3 AND c.chat_jid=$4 AND m.wa_id=$5 AND m.direction='outbound' AND m.status IN ('sending','unknown','sent') FOR UPDATE OF m", n.App, n.Tenant, n.Account, chat, string(waid)).Scan(&id, &conv, &group)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, "INSERT INTO gateway.message_receipts(application_id,tenant_id,account_id,message_id,recipient_ref,rank,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(application_id,tenant_id,account_id,message_id,recipient_ref) DO UPDATE SET rank=EXCLUDED.rank,observed_at=EXCLUDED.observed_at WHERE gateway.message_receipts.rank<EXCLUDED.rank", n.App, n.Tenant, n.Account, id, recipient, rank, at)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if _, err = tx.Exec(ctx, "UPDATE gateway.messages SET status='sent',sent_at=coalesce(sent_at,$5),revision=revision+1 WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND id=$4", n.App, n.Tenant, n.Account, id, at); err != nil {
				return err
			}
			label := "delivered"
			if rank == 2 {
				label = "read"
			}
			if err = emit(ctx, tx, n, group, "message.status", map[string]any{"message_id": id, "conversation_id": conv, "status": "sent", "receipt_status": label, "recipient_ref": recipient, "receipt_at": at}); err != nil {
				return err
			}
		}
		return nil
	})
}
