package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.mau.fi/whatsmeow/types/events"
	"whatsapp.apderis.com/gateway/internal/account"
	"whatsapp.apderis.com/gateway/internal/admin"
	"whatsapp.apderis.com/gateway/internal/callback"
	"whatsapp.apderis.com/gateway/internal/chat"
	"whatsapp.apderis.com/gateway/internal/config"
	"whatsapp.apderis.com/gateway/internal/httpapi"
	"whatsapp.apderis.com/gateway/internal/monitor"
	"whatsapp.apderis.com/gateway/internal/securityheaders"
	"whatsapp.apderis.com/gateway/internal/webhook"
	"whatsapp.apderis.com/gateway/internal/whatsapp"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	callback.Configure(cfg.CallbackHosts, cfg.CallbackInternalHosts)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dbURL := url.URL{
		Scheme:   "postgres",
		Host:     cfg.DBAddress,
		User:     url.UserPassword("owafs_app", cfg.Password),
		Path:     "/owafs",
		RawQuery: url.Values{"sslmode": {cfg.DBSSLMode}, "connect_timeout": {"2"}}.Encode(),
	}
	if cfg.DBRootCert != "" {
		query := dbURL.Query()
		query.Set("sslrootcert", cfg.DBRootCert)
		dbURL.RawQuery = query.Encode()
	}
	db, err := pgxpool.New(ctx, dbURL.String())
	if err != nil {
		return errors.New("konfigurasi PostgreSQL tidak valid")
	}
	defer db.Close()
	adminPanel, err := admin.New(db, admin.Config{User: cfg.AdminUser, PasswordHash: cfg.AdminPasswordHash, TOTPSecret: cfg.AdminTOTPSecret, AllowedIPs: cfg.AdminAllowedIPs, TrustedProxies: cfg.AdminTrustedProxies})
	if err != nil {
		return errors.New("konfigurasi admin tidak valid")
	}
	if monitor.ValidateEndpoint(cfg.AlertEndpoint) != nil {
		return errors.New("konfigurasi alert tidak valid")
	}
	storeCtx, cancelStore := context.WithTimeout(ctx, 45*time.Second)
	waStore, err := whatsapp.Open(storeCtx, dbURL.String())
	cancelStore()
	if err != nil {
		return errors.New("gagal menyiapkan penyimpanan sesi WhatsApp")
	}
	defer waStore.Close()
	mediaKey := sha256.Sum256([]byte("owafs-media-v1:" + cfg.Password))
	key := mediaKey[:]
	if cfg.MediaKey != "" {
		key, err = base64.StdEncoding.DecodeString(cfg.MediaKey)
		if err != nil || len(key) != 32 {
			return errors.New("konfigurasi kunci media tidak valid")
		}
	}
	if cfg.MediaDir != "" && (!filepath.IsAbs(cfg.MediaDir) || os.MkdirAll(cfg.MediaDir, 0700) != nil) {
		return errors.New("konfigurasi direktori media tidak valid")
	}
	chats := &chat.Store{DB: db, MediaKey: key, MediaDir: cfg.MediaDir}
	sessions, err := whatsapp.StartSessions(ctx, db, waStore, logger, whatsapp.Handlers{Message: func(scope whatsapp.SessionScope, event *events.Message) {
		ingest, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := chats.Ingest(ingest, chat.Scope{App: scope.App, Tenant: scope.Tenant, Account: scope.Account}, event); err != nil && ctx.Err() == nil {
			logger.Warn("message_ingest_failed")
		}
	}, Receipt: func(scope whatsapp.SessionScope, event *events.Receipt) {
		ingest, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := chats.Receipt(ingest, chat.Scope{App: scope.App, Tenant: scope.Tenant, Account: scope.Account}, event); err != nil && ctx.Err() == nil {
			logger.Warn("receipt_ingest_failed")
		}
	}})
	if err != nil {
		return errors.New("gagal memperoleh kepemilikan sesi WhatsApp")
	}
	defer sessions.Close()
	var queueWorkers sync.WaitGroup
	queueWorkers.Add(1)
	go func() { defer queueWorkers.Done(); monitor.Run(ctx, db, cfg.AlertEndpoint, logger) }()
	queueWorkers.Add(1)
	go func() {
		defer queueWorkers.Done()
		chats.RunRetention(ctx, func(code string) { logger.Warn(code) })
	}()
	queueWorkers.Add(1)
	go func() {
		defer queueWorkers.Done()
		chats.RunReads(ctx, func(ctx context.Context, j chat.ReadJob) error {
			return sessions.MarkRead(ctx, whatsapp.SessionScope{App: j.Scope.App, Tenant: j.Scope.Tenant, Account: j.Scope.Account}, j.Chat, j.Sender, j.WAID)
		}, func(code string) { logger.Warn(code) })
	}()
	queueWorkers.Add(1)
	go func() {
		defer queueWorkers.Done()
		webhook.Run(ctx, db, func(code string) { logger.Warn(code) })
	}()
	queueWorkers.Add(1)
	go func() {
		defer queueWorkers.Done()
		chats.RunActions(ctx, func(ctx context.Context, action chat.Action) (bool, error) {
			id := strings.ToUpper(strings.ReplaceAll(action.ID, "-", ""))
			_, attempted, err := sessions.SendAction(ctx, whatsapp.SessionScope{App: action.Scope.App, Tenant: action.Scope.Tenant, Account: action.Scope.Account},
				action.JID, id, &whatsapp.MessageAction{Kind: action.Kind, TargetID: action.TargetWAID, Sender: action.Sender, Body: action.Body})
			return attempted, err
		}, func(code string) { logger.Warn(code) })
	}()
	for i := 0; i < 4; i++ {
		queueWorkers.Add(1)
		go func() {
			defer queueWorkers.Done()
			chats.Run(ctx, func(ctx context.Context, job chat.Job) (bool, error) {
				var reply *whatsapp.ReplyTarget
				if job.Reply != nil {
					reply = &whatsapp.ReplyTarget{ID: job.Reply.ID, Sender: job.Reply.Sender, Text: job.Reply.Text}
				}
				_, attempted, err := sessions.SendText(ctx, whatsapp.SessionScope{App: job.Scope.App, Tenant: job.Scope.Tenant, Account: job.Scope.Account}, job.JID, job.WAID, job.Body, reply, job.ForwardFrom != "")
				return attempted, err
			}, func(code string) { logger.Warn(code) })
		}()
	}
	defer func() { stop(); queueWorkers.Wait() }()
	pairings := whatsapp.NewPairings(ctx, waStore, db)
	defer pairings.Close()

	check := func(ctx context.Context) error {
		if !sessions.Ready() {
			return errors.New("session ownership unavailable")
		}
		var allowed bool
		err := db.QueryRow(ctx, `SELECT has_schema_privilege(current_user, 'gateway', 'USAGE')
			AND has_column_privilege('gateway.applications','key_hash','SELECT')
			AND has_table_privilege('gateway.tenants','SELECT')
			AND has_column_privilege('gateway.tenants','name','UPDATE')
			AND has_column_privilege('gateway.tenants','application_id','INSERT')
			AND has_column_privilege('gateway.tenants','external_id','INSERT')
			AND has_column_privilege('gateway.tenants','name','INSERT')
			AND has_table_privilege('gateway.entitlements','SELECT')
			AND has_column_privilege('gateway.entitlements','version','INSERT')
			AND has_table_privilege('gateway.accounts','SELECT')
			AND has_table_privilege('gateway.accounts','DELETE')
			AND has_table_privilege('gateway.account_reservation_requests','SELECT')`).Scan(&allowed)
		if err != nil {
			return err
		}
		if !allowed {
			return errors.New("schema unavailable")
		}
		return waStore.Check(ctx)
	}
	mux := http.NewServeMux()
	mux.Handle("/admin", adminPanel)
	mux.Handle("/admin/", adminPanel)
	mux.Handle("/", httpapi.NewWithChat(logger, check, db, pairings, sessions, chats))
	srv := &http.Server{
		Handler:           securityheaders.Wrap(mux),
		ReadTimeout:       8 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		// net/http diagnostics can include raw request data.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	listener, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return errors.New("gagal membuka alamat HTTP, periksa host dan port")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.Serve(listener)
	}()
	logger.Info("gateway_start", "address", cfg.Address)
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			sweep, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := account.CleanupExpired(sweep, db)
			cancel()
			if err != nil && ctx.Err() == nil {
				logger.Warn("reservation_cleanup_failed")
			}
			sweep, cancel = context.WithTimeout(ctx, 30*time.Second)
			err = account.EnforceDowngrades(sweep, db)
			cancel()
			if err != nil && ctx.Err() == nil {
				logger.Warn("account_downgrade_failed")
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	defer func() { stop(); <-cleanupDone }()
	select {
	case <-done:
		return errors.New("server HTTP berhenti tanpa permintaan shutdown")
	case <-ctx.Done():
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			return errors.New("gagal menghentikan server HTTP")
		}
		logger.Info("gateway_stop")
		return nil
	}
}
