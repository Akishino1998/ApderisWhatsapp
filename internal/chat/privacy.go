package chat

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"whatsapp.apderis.com/gateway/internal/access"
)

func contentKind(e *events.Message) string {
	if e.IsViewOnce || e.IsViewOnceV2 || e.IsViewOnceV2Extension || e.IsSpoiler ||
		e.Message.GetImageMessage().GetViewOnce() || e.Message.GetVideoMessage().GetViewOnce() || e.Message.GetAudioMessage().GetViewOnce() {
		return "view_once"
	}
	if e.IsEphemeral {
		return "ephemeral"
	}
	m := e.Message
	switch {
	case m.GetConversation() != "" || m.GetExtendedTextMessage().GetText() != "":
		return "text"
	case m.GetImageMessage() != nil:
		return "image"
	case m.GetVideoMessage() != nil:
		return "video"
	case m.GetDocumentMessage() != nil:
		return "document"
	case m.GetAudioMessage() != nil:
		return "audio"
	case m.GetStickerMessage() != nil || e.IsLottieSticker || e.IsAudioSticker:
		return "sticker"
	case m.GetLocationMessage() != nil || m.GetLiveLocationMessage() != nil:
		return "location"
	case m.GetContactMessage() != nil || m.GetContactsArrayMessage() != nil:
		return "contact"
	case m.GetPollCreationMessage() != nil || m.GetPollCreationMessageV2() != nil || m.GetPollCreationMessageV3() != nil || m.GetPollCreationMessageV4() != nil || m.GetPollCreationMessageV5() != nil || m.GetPollCreationMessageV6() != nil:
		return "poll"
	}
	return ""
}

// mutate only accepts a protocol change for the same chat and sender.
// Revocations create a tombstone even when the original has not arrived.
func (s *Store) mutate(ctx context.Context, n Scope, e *events.Message) (bool, error) {
	p := e.Message.GetProtocolMessage()
	if p == nil || (p.GetType() != waE2E.ProtocolMessage_REVOKE && p.GetType() != waE2E.ProtocolMessage_MESSAGE_EDIT) {
		return false, nil
	}
	key := p.GetKey()
	chat := e.Info.Chat.ToNonAD()
	if key.GetID() == "" || e.Info.Timestamp.IsZero() || (chat.Server != types.DefaultUserServer && chat.Server != types.HiddenUserServer && chat.Server != types.GroupServer) {
		return true, nil
	}
	if raw := key.GetRemoteJID(); raw != "" {
		jid, err := types.ParseJID(raw)
		if err != nil || jid.ToNonAD() != chat {
			return true, nil
		}
	}
	if raw := key.GetParticipant(); raw != "" {
		jid, err := types.ParseJID(raw)
		if err != nil || jid.ToNonAD() != e.Info.Sender.ToNonAD() {
			return true, nil
		}
	}
	sender := e.Info.Sender.ToNonAD().String()
	direction, status := "inbound", "received"
	if e.Info.IsFromMe {
		sender, direction, status = "self", "outbound", "sent"
	}
	at := e.Info.Timestamp
	if p.GetTimestampMS() > 0 {
		at = time.UnixMilli(p.GetTimestampMS()).UTC()
	}
	revoked := p.GetType() == waE2E.ProtocolMessage_REVOKE
	body, kind := "", "revoked"
	if !revoked {
		edited := &events.Message{Message: p.GetEditedMessage(), IsEphemeral: e.IsEphemeral, IsViewOnce: e.IsViewOnce, IsViewOnceV2: e.IsViewOnceV2, IsViewOnceV2Extension: e.IsViewOnceV2Extension, IsSpoiler: e.IsSpoiler}
		kind = contentKind(edited)
		if kind == "" {
			return true, nil
		}
		if kind == "text" {
			body = edited.Message.GetConversation()
			if body == "" {
				body = edited.Message.GetExtendedTextMessage().GetText()
			}
			if !validBody(body) {
				return true, nil
			}
		}
	}
	err := access.Scoped(ctx, s.DB, n.App, func(tx pgx.Tx) error {
		var conv string
		err := tx.QueryRow(ctx, "SELECT id::text FROM gateway.conversations WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND chat_jid=$4", n.App, n.Tenant, n.Account, chat.String()).Scan(&conv)
		if errors.Is(err, pgx.ErrNoRows) && revoked {
			err = tx.QueryRow(ctx, "INSERT INTO gateway.conversations(application_id,tenant_id,account_id,chat_jid,is_group,last_message_at) SELECT $1,$2,$3,$4,$5,$6 FROM gateway.accounts WHERE application_id=$1 AND tenant_id=$2 AND id=$3 AND ownership_state='active' ON CONFLICT(application_id,tenant_id,account_id,chat_jid) DO UPDATE SET chat_jid=EXCLUDED.chat_jid RETURNING id::text", n.App, n.Tenant, n.Account, chat.String(), e.Info.IsGroup, at).Scan(&conv)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var id string
		if revoked {
			err = tx.QueryRow(ctx, "INSERT INTO gateway.messages(application_id,tenant_id,account_id,conversation_id,wa_id,sender_ref,direction,source,body,business_at,status,content_kind,mutation_at) VALUES($1,$2,$3,$4,$5,$6,$7,'whatsapp','',$8,$9,'revoked',$8) ON CONFLICT(application_id,tenant_id,account_id,conversation_id,wa_id,sender_ref) DO UPDATE SET body='',content_kind='revoked',mutation_at=EXCLUDED.mutation_at,revision=gateway.messages.revision+1 WHERE gateway.messages.content_kind<>'revoked' RETURNING id::text", n.App, n.Tenant, n.Account, conv, key.GetID(), sender, direction, at, status).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, "UPDATE gateway.messages SET body=$7,content_kind=$8,mutation_at=$9,revision=revision+1 WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND conversation_id=$4 AND wa_id=$5 AND sender_ref=$6 AND content_kind NOT IN ('revoked','expired') AND (mutation_at IS NULL OR mutation_at<$9) RETURNING id::text", n.App, n.Tenant, n.Account, conv, key.GetID(), sender, body, kind, at).Scan(&id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM gateway.media_descriptors WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4", n.App, n.Tenant, n.Account, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM gateway.message_reactions WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4", n.App, n.Tenant, n.Account, id); err != nil {
			return err
		}
		event := "message.edited"
		if revoked {
			event = "message.revoked"
		}
		return emit(ctx, tx, n, e.Info.IsGroup, event, map[string]string{"conversation_id": conv, "message_id": id})
	})
	return true, err
}
