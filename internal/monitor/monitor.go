package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/storage"
)

type Counts struct {
	Disconnected int64 `json:"disconnected_accounts"`
	DeadWebhooks int64 `json:"dead_webhooks"`
	OldQueue     int64 `json:"old_queue"`
	Unknown      int64 `json:"unknown_sends"`
}

func Measure(ctx context.Context, db *pgxpool.Pool) (Counts, error) {
	var c Counts
	apps, err := storage.New(db).ListApplications(ctx)
	if err != nil {
		return c, err
	}
	for _, app := range apps {
		err = access.Scoped(ctx, db, app, func(tx pgx.Tx) error {
			var n Counts
			err := tx.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM gateway.accounts WHERE application_id=$1 AND ownership_state='active' AND connection_state<>'connected'),
				(SELECT count(*) FROM gateway.webhook_deliveries WHERE application_id=$1 AND state='dead'),
				(SELECT count(*) FROM gateway.messages WHERE application_id=$1 AND status IN ('queued','scheduled') AND available_at<clock_timestamp()-interval '5 minutes'),
				(SELECT count(*) FROM gateway.messages WHERE application_id=$1 AND status='unknown')`, app).Scan(&n.Disconnected, &n.DeadWebhooks, &n.OldQueue, &n.Unknown)
			c.Disconnected += n.Disconnected
			c.DeadWebhooks += n.DeadWebhooks
			c.OldQueue += n.OldQueue
			c.Unknown += n.Unknown
			return err
		})
		if err != nil {
			return c, err
		}
	}
	return c, nil
}

func ValidateEndpoint(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return errors.New("invalid_alert_endpoint")
	}
	return nil
}

// Run emits metadata-only alerts. A configured HTTPS endpoint receives the
// same aggregate counts. Delivery failures are retried at the next interval.
func Run(ctx context.Context, db *pgxpool.Pool, endpoint string, log *slog.Logger) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var last Counts
	var lastSent time.Time
	for ctx.Err() == nil {
		stats := db.Stat()
		log.Info("database_pool", "acquired", stats.AcquiredConns(), "max", stats.MaxConns(), "empty_acquires", stats.EmptyAcquireCount(), "empty_wait_ms", stats.EmptyAcquireWaitTime().Milliseconds(), "canceled_acquires", stats.CanceledAcquireCount())
		c, err := Measure(ctx, db)
		if err != nil {
			log.Warn("monitor_measure_failed")
		} else if c != (Counts{}) {
			log.Warn("gateway_alert", "counts", c)
			if endpoint != "" && (c != last || time.Since(lastSent) >= 30*time.Minute) {
				body, _ := json.Marshal(c)
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
				if err == nil {
					req.Header.Set("Content-Type", "application/json")
					resp, e := client.Do(req)
					if e == nil {
						resp.Body.Close()
						if resp.StatusCode >= 200 && resp.StatusCode < 300 {
							last = c
							lastSent = time.Now()
						} else {
							log.Warn("monitor_delivery_failed")
						}
					} else {
						log.Warn("monitor_delivery_failed")
					}
				}
			}
		} else {
			last = Counts{}
			lastSent = time.Time{}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
