package chat

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"whatsapp.apderis.com/gateway/internal/access"
)

type Event struct {
	ID       string          `json:"event_id"`
	Type     string          `json:"type"`
	At       time.Time       `json:"occurred_at"`
	Data     json.RawMessage `json:"data"`
	Sequence int64           `json:"-"`
}

func head(ctx context.Context, tx pgx.Tx, n Scope) (int64, error) {
	var seq int64
	err := tx.QueryRow(ctx, "SELECT coalesce((SELECT next_seq FROM gateway.chat_streams WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3),0)", n.App, n.Tenant, n.Account).Scan(&seq)
	return seq, err
}

func eventsAfter(ctx context.Context, tx pgx.Tx, n Scope, c access.Claims, seq int64) ([]Event, error) {
	out := []Event{}
	rows, err := tx.Query(ctx, "SELECT id::text,event_type,occurred_at,data,seq FROM gateway.chat_events WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND seq>$4 AND (NOT is_group OR $5) ORDER BY seq LIMIT 100", n.App, n.Tenant, n.Account, seq, c.Has("whatsapp.group"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Type, &e.At, &e.Data, &e.Sequence); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LiveHead and LiveEvents keep the sequence private to the server.
func (s *Store) LiveHead(ctx context.Context, c access.Claims) (int64, error) {
	var seq int64
	if !c.Has("whatsapp.view") {
		return 0, access.ErrDenied
	}
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error { var err error; seq, err = head(ctx, tx, n); return err })
	return seq, err
}

func (s *Store) LiveEvents(ctx context.Context, c access.Claims, seq int64) ([]Event, error) {
	if !c.Has("whatsapp.view") {
		return nil, access.ErrDenied
	}
	var out []Event
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error { var err error; out, err = eventsAfter(ctx, tx, n, c, seq); return err })
	return out, err
}

// Changes issues a short-lived cursor bound to the user, account and permission version.
func (s *Store) Changes(ctx context.Context, c access.Claims, cursor string) ([]Event, string, error) {
	if !c.Has("whatsapp.view") {
		return nil, "", access.ErrDenied
	}
	if cursor != "" {
		if _, err := uuid.Parse(cursor); err != nil {
			return nil, "", ErrInput
		}
	}
	var out []Event
	var next string
	err := s.user(ctx, c, func(tx pgx.Tx, n Scope) error {
		var seq int64
		if cursor == "" {
			var err error
			seq, err = head(ctx, tx, n)
			if err != nil {
				return err
			}
			out = []Event{}
		} else {
			err := tx.QueryRow(ctx, "SELECT seq FROM gateway.sync_cursors WHERE token=$1 AND application_id=$2 AND tenant_id=$3 AND account_id=$4 AND user_ref=$5 AND permission_version=$6 AND expires_at>clock_timestamp()", cursor, n.App, n.Tenant, n.Account, c.User, c.Version).Scan(&seq)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrConflict
			}
			if err != nil {
				return err
			}
			out, err = eventsAfter(ctx, tx, n, c, seq)
			if err != nil {
				return err
			}
			if len(out) > 0 {
				seq = out[len(out)-1].Sequence
			}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM gateway.sync_cursors WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND expires_at<=clock_timestamp()", n.App, n.Tenant, n.Account); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "INSERT INTO gateway.sync_cursors(application_id,tenant_id,account_id,user_ref,permission_version,seq) VALUES($1,$2,$3,$4,$5,$6) RETURNING token::text", n.App, n.Tenant, n.Account, c.User, c.Version, seq).Scan(&next)
	})
	return out, next, err
}
