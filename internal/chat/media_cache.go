package chat

import (
	"context"
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"whatsapp.apderis.com/gateway/internal/access"
)

func (s *Store) cachePath(app pgtype.UUID, file string) (string, error) {
	id, err := uuid.Parse(file)
	if err != nil || s.MediaDir == "" {
		return "", ErrMediaUnavailable
	}
	return filepath.Join(s.MediaDir, app.String()+"_"+id.String()+".media"), nil
}

// CachedMedia is called after Media has checked the current read grant.
func (s *Store) CachedMedia(ctx context.Context, n Scope, id string) ([]byte, error) {
	if s.MediaDir == "" {
		return nil, ErrMediaUnavailable
	}
	var file string
	var size int64
	err := access.Scoped(ctx, s.DB, n.App, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT c.file_id::text,c.byte_length FROM gateway.media_cache c
			JOIN gateway.messages m ON m.application_id=c.application_id AND m.tenant_id=c.tenant_id AND m.account_id=c.account_id AND m.id=c.message_id
			JOIN LATERAL (SELECT media_bytes,media_days FROM gateway.entitlements e WHERE e.application_id=c.application_id
				AND e.tenant_id=c.tenant_id AND e.effective_at<=clock_timestamp() ORDER BY version DESC LIMIT 1) e ON true
			WHERE c.application_id=$1 AND c.tenant_id=$2 AND c.account_id=$3 AND c.message_id=$4
			AND e.media_bytes>0 AND (e.media_days IS NULL OR m.business_at>=clock_timestamp()-make_interval(days=>e.media_days))`,
			n.App, n.Tenant, n.Account, id).Scan(&file, &size)
	})
	if err != nil || size <= 0 || size > MaxMediaBytes {
		return nil, ErrMediaUnavailable
	}
	valid := false
	defer func() {
		if !valid {
			_ = access.Scoped(ctx, s.DB, n.App, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "DELETE FROM gateway.media_cache WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4 AND file_id=$5", n.App, n.Tenant, n.Account, id, file)
				return err
			})
		}
	}()
	path, err := s.cachePath(n.App, file)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrMediaUnavailable
	}
	defer f.Close()
	aead, err := s.mediaCipher()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, size+int64(aead.NonceSize()+aead.Overhead())+1))
	if err != nil || int64(len(raw)) != size+int64(aead.NonceSize()+aead.Overhead()) {
		return nil, ErrMediaUnavailable
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], append([]byte("cache:"), mediaAAD(n, id)...))
	if err != nil {
		return nil, ErrMediaUnavailable
	}
	valid = true
	return plain, nil
}

// CacheMedia reserves tenant quota under a transaction lock. A full or
// unconfigured quota leaves the caller free to serve its temporary download.
func (s *Store) CacheMedia(ctx context.Context, n Scope, id string, content []byte) error {
	if s.MediaDir == "" || len(content) == 0 || int64(len(content)) > MaxMediaBytes {
		return ErrMediaUnavailable
	}
	aead, err := s.mediaCipher()
	if err != nil {
		return err
	}
	file := uuid.NewString()
	path, err := s.cachePath(n.App, file)
	if err != nil {
		return err
	}
	err = access.Scoped(ctx, s.DB, n.App, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,20))", n.App.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,19))", n.App.String()+":"+n.Tenant.String()); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gateway.media_cache WHERE application_id=$1 AND tenant_id=$2 AND account_id=$3 AND message_id=$4)", n.App, n.Tenant, n.Account, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrMediaUnavailable
		}
		var eligible bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM gateway.media_descriptors d
			JOIN gateway.messages m ON m.application_id=d.application_id AND m.tenant_id=d.tenant_id
			AND m.account_id=d.account_id AND m.id=d.message_id
			JOIN LATERAL (SELECT media_days FROM gateway.entitlements e WHERE e.application_id=d.application_id
			AND e.tenant_id=d.tenant_id AND e.effective_at<=clock_timestamp() ORDER BY version DESC LIMIT 1) e ON true
			WHERE d.application_id=$1 AND d.tenant_id=$2 AND d.account_id=$3 AND d.message_id=$4
			AND d.byte_length=$5 AND (e.media_days IS NULL OR m.business_at>=clock_timestamp()-make_interval(days=>e.media_days)))`,
			n.App, n.Tenant, n.Account, id, int64(len(content))).Scan(&eligible); err != nil {
			return err
		}
		if !eligible {
			return ErrMediaUnavailable
		}
		var quota *int64
		var used int64
		if err := tx.QueryRow(ctx, `SELECT media_bytes FROM gateway.entitlements WHERE application_id=$1 AND tenant_id=$2
			AND effective_at<=clock_timestamp() ORDER BY version DESC LIMIT 1`, n.App, n.Tenant).Scan(&quota); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT coalesce(sum(byte_length),0)::bigint FROM gateway.media_cache WHERE application_id=$1 AND tenant_id=$2", n.App, n.Tenant).Scan(&used); err != nil {
			return err
		}
		if quota == nil || used > *quota || int64(len(content)) > *quota-used {
			return ErrMediaUnavailable
		}
		nonce := make([]byte, aead.NonceSize())
		if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
			return err
		}
		sealed := aead.Seal(nonce, nonce, content, append([]byte("cache:"), mediaAAD(n, id)...))
		if err := os.WriteFile(path, sealed, 0600); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO gateway.media_cache(application_id,tenant_id,account_id,message_id,file_id,byte_length)
			VALUES($1,$2,$3,$4,$5,$6)`, n.App, n.Tenant, n.Account, id, file, int64(len(content)))
		return err
	})
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// SweepMediaCache evicts entries when limits change and removes orphaned
// encrypted files. The application lock protects uncommitted writes.
func (s *Store) SweepMediaCache(ctx context.Context, app pgtype.UUID) error {
	if s.MediaDir == "" {
		return nil
	}
	err := access.Scoped(ctx, s.DB, app, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH ranked AS (
			SELECT c.file_id, e.media_bytes, e.media_days, m.business_at,
			sum(c.byte_length) OVER (PARTITION BY c.tenant_id ORDER BY c.created_at DESC,c.file_id) AS total
			FROM gateway.media_cache c JOIN gateway.messages m ON m.application_id=c.application_id AND m.tenant_id=c.tenant_id
			AND m.account_id=c.account_id AND m.id=c.message_id
			JOIN LATERAL (SELECT media_bytes,media_days FROM gateway.entitlements e WHERE e.application_id=c.application_id
			AND e.tenant_id=c.tenant_id AND e.effective_at<=clock_timestamp() ORDER BY version DESC LIMIT 1) e ON true
			WHERE c.application_id=$1)
			DELETE FROM gateway.media_cache c USING ranked r WHERE c.application_id=$1 AND c.file_id=r.file_id
			AND (r.media_bytes IS NULL OR r.total>r.media_bytes OR
			(r.media_days IS NOT NULL AND r.business_at<clock_timestamp()-make_interval(days=>r.media_days)))`, app)
		return err
	})
	if err != nil {
		return err
	}
	files, err := os.ReadDir(s.MediaDir)
	if err != nil {
		return err
	}
	prefix := app.String() + "_"
	for _, entry := range files {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".media") {
			continue
		}
		file := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".media")
		if _, err := uuid.Parse(file); err != nil {
			continue
		}
		err = access.Scoped(ctx, s.DB, app, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,20))", app.String()); err != nil {
				return err
			}
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gateway.media_cache WHERE application_id=$1 AND file_id=$2)", app, file).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				_ = os.Remove(filepath.Join(s.MediaDir, name))
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
