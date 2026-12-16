package chat

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"whatsapp.apderis.com/gateway/internal/access"
)

const MaxMediaBytes int64 = 32 << 20

var ErrMediaUnavailable = errors.New("media_unavailable")

type mediaInfo interface {
	GetDirectPath() string
	GetMediaKey() []byte
	GetFileSHA256() []byte
	GetFileEncSHA256() []byte
	GetFileLength() uint64
}

type descriptor struct {
	Kind               string
	Path               string
	Key, Hash, EncHash []byte
	Length             uint64
}

func mediaPart(e *events.Message, kind string) mediaInfo {
	switch kind {
	case "image":
		return e.Message.GetImageMessage()
	case "video":
		return e.Message.GetVideoMessage()
	case "audio":
		return e.Message.GetAudioMessage()
	case "document":
		return e.Message.GetDocumentMessage()
	case "sticker":
		return e.Message.GetStickerMessage()
	}
	return nil
}

func (s *Store) mediaCipher() (cipher.AEAD, error) {
	if len(s.MediaKey) != 32 {
		return nil, ErrMediaUnavailable
	}
	block, err := aes.NewCipher(s.MediaKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func mediaAAD(n Scope, id string) []byte {
	return []byte(n.App.String() + ":" + n.Tenant.String() + ":" + n.Account.String() + ":" + id)
}

func (s *Store) saveMedia(ctx context.Context, tx pgx.Tx, n Scope, id, kind string, e *events.Message) error {
	m := mediaPart(e, kind)
	if m == nil || len(s.MediaKey) != 32 {
		return nil
	}
	d := descriptor{Kind: kind, Path: m.GetDirectPath(), Key: m.GetMediaKey(), Hash: m.GetFileSHA256(), EncHash: m.GetFileEncSHA256(), Length: m.GetFileLength()}
	if len(d.Path) == 0 || len(d.Path) > 4096 || len(d.Key) != 32 || len(d.Hash) != 32 || len(d.EncHash) != 32 || d.Length == 0 || d.Length > uint64(MaxMediaBytes) {
		return nil
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	aead, err := s.mediaCipher()
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	sealed := aead.Seal(nonce, nonce, raw, mediaAAD(n, id))
	_, err = tx.Exec(ctx, "INSERT INTO gateway.media_descriptors(application_id,tenant_id,account_id,message_id,descriptor,byte_length) VALUES($1,$2,$3,$4,$5,$6)", n.App, n.Tenant, n.Account, id, sealed, int64(d.Length))
	return err
}

// Media resolves a descriptor only after checking account and group access.
func (s *Store) Media(ctx context.Context, c access.Claims, id string) (whatsmeow.DownloadableMessage, error) {
	if !c.Has("whatsapp.view") {
		return nil, access.ErrDenied
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrInput
	}
	var sealed []byte
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		err := tx.QueryRow(ctx, "SELECT d.descriptor FROM gateway.media_descriptors d JOIN gateway.messages m ON m.application_id=d.application_id AND m.tenant_id=d.tenant_id AND m.account_id=d.account_id AND m.id=d.message_id JOIN gateway.conversations v ON v.application_id=m.application_id AND v.tenant_id=m.tenant_id AND v.account_id=m.account_id AND v.id=m.conversation_id JOIN LATERAL (SELECT media_days FROM gateway.entitlements e WHERE e.application_id=d.application_id AND e.tenant_id=d.tenant_id AND e.effective_at<=clock_timestamp() ORDER BY version DESC LIMIT 1) e ON true WHERE d.application_id=$1 AND d.tenant_id=$2 AND d.account_id=$3 AND d.message_id=$4 AND (NOT v.is_group OR $5) AND m.content_kind IN ('image','video','audio','document','sticker') AND (e.media_days IS NULL OR m.business_at>=clock_timestamp()-make_interval(days=>e.media_days))", n.App, n.Tenant, n.Account, id, c.Has("whatsapp.group")).Scan(&sealed)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMediaUnavailable
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	aead, err := s.mediaCipher()
	if err != nil || len(sealed) < aead.NonceSize() {
		return nil, ErrMediaUnavailable
	}
	n := ScopeOf(c)
	raw, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], mediaAAD(n, id))
	if err != nil {
		return nil, ErrMediaUnavailable
	}
	var d descriptor
	if json.Unmarshal(raw, &d) != nil || d.Length == 0 || d.Length > uint64(MaxMediaBytes) {
		return nil, ErrMediaUnavailable
	}
	switch d.Kind {
	case "image":
		return &waE2E.ImageMessage{DirectPath: &d.Path, MediaKey: d.Key, FileSHA256: d.Hash, FileEncSHA256: d.EncHash}, nil
	case "video":
		return &waE2E.VideoMessage{DirectPath: &d.Path, MediaKey: d.Key, FileSHA256: d.Hash, FileEncSHA256: d.EncHash}, nil
	case "audio":
		return &waE2E.AudioMessage{DirectPath: &d.Path, MediaKey: d.Key, FileSHA256: d.Hash, FileEncSHA256: d.EncHash}, nil
	case "document":
		return &waE2E.DocumentMessage{DirectPath: &d.Path, MediaKey: d.Key, FileSHA256: d.Hash, FileEncSHA256: d.EncHash}, nil
	case "sticker":
		return &waE2E.StickerMessage{DirectPath: &d.Path, MediaKey: d.Key, FileSHA256: d.Hash, FileEncSHA256: d.EncHash}, nil
	}
	return nil, ErrMediaUnavailable
}
