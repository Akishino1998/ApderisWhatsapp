package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/chat"
	"whatsapp.apderis.com/gateway/internal/whatsapp"
)

func mediaRoutes(r chi.Router, db *pgxpool.Pool, store *chat.Store, sessions *whatsapp.Sessions) {
	r.Get("/v1/accounts/{account}/media/{message}", browser(db, "whatsapp.view", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		id := chi.URLParam(r, "message")
		message, err := store.Media(r.Context(), c, id)
		if errors.Is(err, chat.ErrMediaUnavailable) {
			apiFailure(w, 410, "media_unavailable")
			return
		}
		if err != nil {
			chatError(w, err)
			return
		}
		if sessions == nil {
			apiFailure(w, 503, "session_unavailable")
			return
		}
		file, err := os.CreateTemp("", "owafs-media-*")
		if err != nil {
			apiFailure(w, 503, "temporary_storage_unavailable")
			return
		}
		defer os.Remove(file.Name())
		defer file.Close()
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		err = sessions.Download(ctx, whatsapp.SessionScope{App: chat.ScopeOf(c).App, Tenant: chat.ScopeOf(c).Tenant, Account: chat.ScopeOf(c).Account}, message, file)
		cancel()
		if err != nil {
			apiFailure(w, 410, "media_source_unavailable")
			return
		}
		if err = access.VerifyReadGrant(r.Context(), db, c); err != nil {
			apiFailure(w, 403, "permission_denied")
			return
		}
		if _, err = store.Media(r.Context(), c, id); err != nil {
			apiFailure(w, 410, "media_unavailable")
			return
		}
		if _, err = file.Seek(0, 0); err != nil {
			apiFailure(w, 503, "temporary_storage_unavailable")
			return
		}
		var head [512]byte
		n, _ := file.Read(head[:])
		mime := http.DetectContentType(head[:n])
		extensions := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "application/pdf": "pdf", "audio/mpeg": "mp3", "video/mp4": "mp4", "audio/ogg": "ogg"}
		ext, ok := extensions[mime]
		if !ok {
			mime = "application/octet-stream"
			ext = "bin"
		}
		if _, err = file.Seek(0, 0); err != nil {
			apiFailure(w, 503, "temporary_storage_unavailable")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Disposition", `attachment; filename="whatsapp-media.`+ext+`"`)
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
		http.ServeContent(w, r, "whatsapp-media.bin", time.Time{}, file)
	}))
}
