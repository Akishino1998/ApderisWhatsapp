package httpapi

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/storage"
)

type limits struct {
	Version     int64     `json:"version"`
	MaxAccounts int32     `json:"max_accounts"`
	MediaBytes  *int64    `json:"media_bytes,omitempty"`
	MessageDays *int32    `json:"message_days,omitempty"`
	MediaDays   *int32    `json:"media_days,omitempty"`
	EffectiveAt time.Time `json:"effective_at"`
}

func optionalInt4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

func optionalInt8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func limitResponse(version int64, accounts int32, bytes pgtype.Int8, messages, media pgtype.Int4, at pgtype.Timestamptz) limits {
	result := limits{Version: version, MaxAccounts: accounts, EffectiveAt: at.Time.UTC()}
	if bytes.Valid {
		result.MediaBytes = &bytes.Int64
	}
	if messages.Valid {
		result.MessageDays = &messages.Int32
	}
	if media.Valid {
		result.MediaDays = &media.Int32
	}
	return result
}

func setEntitlement(r *http.Request, q *storage.Queries, app pgtype.UUID) (any, error) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "tenant")) != nil {
		return nil, errInput
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return nil, errInput
	}
	var input limits
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
		input.Version < 1 || input.MaxAccounts < 1 ||
		(input.MediaBytes != nil && *input.MediaBytes < 0) ||
		(input.MessageDays != nil && *input.MessageDays < 1) ||
		(input.MediaDays != nil && *input.MediaDays < 1) ||
		input.EffectiveAt.IsZero() || input.EffectiveAt.Year() < 1970 || input.EffectiveAt.Year() > 9998 {
		return nil, errInput
	}
	// PostgreSQL stores timestamps at microsecond precision.
	input.EffectiveAt = input.EffectiveAt.UTC().Truncate(time.Microsecond)
	if _, err := q.LockTenant(r.Context(), storage.LockTenantParams{ApplicationID: app, ID: id}); err != nil {
		return nil, err
	}
	latest, err := q.LatestEntitlement(r.Context(), storage.LatestEntitlementParams{ApplicationID: app, TenantID: id})
	if err != nil {
		return nil, err
	}
	bytes, messages, media := optionalInt8(input.MediaBytes), optionalInt4(input.MessageDays), optionalInt4(input.MediaDays)
	if input.Version == latest.Version {
		if input.MaxAccounts != latest.MaxAccounts || bytes != latest.MediaBytes || messages != latest.MessageDays ||
			media != latest.MediaDays || !input.EffectiveAt.Equal(latest.EffectiveAt.Time) {
			return nil, errConflict
		}
		return limitResponse(latest.Version, latest.MaxAccounts, latest.MediaBytes, latest.MessageDays, latest.MediaDays, latest.EffectiveAt), nil
	}
	if input.Version < latest.Version || input.EffectiveAt.Before(latest.EffectiveAt.Time) {
		return nil, errConflict
	}
	row, err := q.InsertEntitlement(r.Context(), storage.InsertEntitlementParams{
		ApplicationID: app, TenantID: id, Version: input.Version, MaxAccounts: input.MaxAccounts,
		MediaBytes: bytes, MessageDays: messages, MediaDays: media,
		EffectiveAt: pgtype.Timestamptz{Time: input.EffectiveAt, Valid: true},
		IsDowngrade: input.MaxAccounts < latest.MaxAccounts,
	})
	if err != nil {
		return nil, err
	}
	return limitResponse(row.Version, row.MaxAccounts, row.MediaBytes, row.MessageDays, row.MediaDays, row.EffectiveAt), nil
}
