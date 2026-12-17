package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"whatsapp.apderis.com/gateway/internal/access"
	"whatsapp.apderis.com/gateway/internal/chat"
)

func chatError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, access.ErrDenied):
		apiFailure(w, 403, "permission_denied")
	case errors.Is(err, chat.ErrInput):
		apiFailure(w, 422, "invalid_request")
	case errors.Is(err, chat.ErrNotFound):
		apiFailure(w, 404, "message_not_found")
	case errors.Is(err, chat.ErrConflict):
		apiFailure(w, 409, "message_conflict")
	default:
		apiFailure(w, 503, "database_unavailable")
	}
}

func chatRoutes(r chi.Router, db *pgxpool.Pool, s *chat.Store) {
	r.Post("/v1/accounts/{account}/messages/{message}/actions", browser(db, "whatsapp.send", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		var body struct {
			Kind string `json:"kind"`
			Text string `json:"text"`
		}
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) != 1 || readBody(r, &body) != nil {
			chatError(w, chat.ErrInput)
			return
		}
		id, err := s.QueueAction(r.Context(), c, chi.URLParam(r, "message"), body.Kind, body.Text, keys[0])
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"action_id": id})
	}))
	r.Get("/v1/accounts/{account}/message-actions/{action}", browser(db, "whatsapp.send", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		state, err := s.ActionStatus(r.Context(), c, chi.URLParam(r, "action"))
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": state})
	}))
	r.Put("/v1/accounts/{account}/conversations/{conversation}/read", browser(db, "whatsapp.view", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		var body struct {
			IDs []string `json:"message_ids"`
		}
		if readBody(r, &body) != nil {
			chatError(w, chat.ErrInput)
			return
		}
		if err := s.Viewed(r.Context(), c, chi.URLParam(r, "conversation"), body.IDs); err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"viewed": true})
	}))
	r.Get("/v1/accounts/{account}/conversations", browser(db, "whatsapp.view", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		out, err := s.Conversations(r.Context(), c)
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 200, out)
	}))
	r.Get("/v1/accounts/{account}/conversations/{conversation}/messages", browser(db, "whatsapp.view", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		var before time.Time
		if raw := r.URL.Query().Get("before"); raw != "" {
			var err error
			before, err = time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				chatError(w, chat.ErrInput)
				return
			}
		}
		out, err := s.History(r.Context(), c, chi.URLParam(r, "conversation"), before)
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 200, out)
	}))
	r.Post("/v1/accounts/{account}/messages", browser(db, "whatsapp.send", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		var body struct {
			Conversation string     `json:"conversation_id"`
			Type         string     `json:"type"`
			Text         string     `json:"text"`
			ReplyTo      string     `json:"reply_to"`
			ForwardFrom  string     `json:"forward_from"`
			SendAt       *time.Time `json:"send_at,omitempty"`
		}
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) != 1 || readBody(r, &body) != nil ||
			(body.Type != "text" && body.Type != "forward") ||
			(body.Type == "text" && body.ForwardFrom != "") ||
			(body.Type == "forward" && (body.ForwardFrom == "" || body.Text != "" || body.ReplyTo != "" || body.SendAt != nil)) {
			chatError(w, chat.ErrInput)
			return
		}
		var at time.Time
		if body.SendAt != nil {
			at = *body.SendAt
		}
		var id string
		var err error
		if body.Type == "forward" {
			id, err = s.QueueForward(r.Context(), c, body.Conversation, body.ForwardFrom, keys[0])
		} else if body.ReplyTo != "" {
			id, err = s.QueueReply(r.Context(), c, body.Conversation, body.Text, keys[0], body.ReplyTo, at)
		} else {
			id, err = s.Queue(r.Context(), c, body.Conversation, body.Text, keys[0], at)
		}
		if err != nil {
			chatError(w, err)
			return
		}
		message, err := s.Message(r.Context(), c, id)
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 202, map[string]string{"message_id": id, "status": message.Status})
	}))
	r.Get("/v1/accounts/{account}/messages/{message}", browser(db, "whatsapp.view", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		out, err := s.Message(r.Context(), c, chi.URLParam(r, "message"))
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 200, out)
	}))
	r.Post("/v1/accounts/{account}/messages/{message}/cancel", browser(db, "whatsapp.send", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		if err := s.Cancel(r.Context(), c, chi.URLParam(r, "message")); err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "cancelled"})
	}))
	r.Get("/v1/accounts/{account}/search", browser(db, "whatsapp.view", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		var dates [2]*time.Time
		for i, key := range []string{"from", "to"} {
			if raw := r.URL.Query().Get(key); raw != "" {
				t, err := time.Parse(time.RFC3339Nano, raw)
				if err != nil {
					chatError(w, chat.ErrInput)
					return
				}
				dates[i] = &t
			}
		}
		out, err := s.SearchFiltered(r.Context(), c, r.URL.Query().Get("q"), r.URL.Query().Get("actor"), dates[0], dates[1])
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 200, out)
	}))
	r.Get("/v1/accounts/{account}/changes", browser(db, "whatsapp.view", func(w http.ResponseWriter, r *http.Request, c access.Claims) {
		out, cursor, err := s.Changes(r.Context(), c, r.URL.Query().Get("cursor"))
		if err != nil {
			chatError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"events": out, "cursor": cursor})
	}))
	r.Post("/v1/realtime/tickets", browser(db, "whatsapp.view", issueTicket(db)))
	r.Get("/v1/realtime", realtime(db, s))
}

func realtime(db *pgxpool.Pool, s *chat.Store) http.HandlerFunc {
	total := make(chan struct{}, 128)
	anonymous := make(chan struct{}, 16)
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case total <- struct{}{}:
			defer func() { <-total }()
		default:
			apiFailure(w, 503, "connection_limit")
			return
		}
		select {
		case anonymous <- struct{}{}:
		default:
			apiFailure(w, 503, "authentication_limit")
			return
		}
		pending := true
		defer func() {
			if pending {
				<-anonymous
			}
		}()
		// Bound upgrades before allocating a WebSocket connection.
		if !access.AllowedOrigin(r.Context(), db, r.Header.Get("Origin")) {
			apiFailure(w, 403, "origin_denied")
			return
		}
		// The origin is checked against the ticket's application before any
		// data is sent. A ticket can be consumed only once.
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(1024)
		authCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		typ, data, err := conn.Read(authCtx)
		cancel()
		var frame struct {
			Ticket string `json:"ticket"`
		}
		if err != nil || typ != websocket.MessageText || json.Unmarshal(data, &frame) != nil {
			_ = conn.Close(websocket.StatusPolicyViolation, "authentication required")
			return
		}
		origin := r.Header.Get("Origin")
		c, err := access.Consume(r.Context(), db, frame.Ticket, origin)
		if err != nil || !c.Has("whatsapp.view") || access.Introspect(r.Context(), db, c) != nil {
			_ = conn.Close(websocket.StatusPolicyViolation, "access denied")
			return
		}
		<-anonymous
		pending = false
		ctx, stop := context.WithDeadline(r.Context(), time.Unix(c.Expires, 0))
		defer stop()
		ctx = conn.CloseRead(ctx)
		seq, err := s.LiveHead(ctx, c)
		if err != nil {
			_ = conn.Close(websocket.StatusPolicyViolation, "access denied")
			return
		}
		write := func(v any) error {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return conn.Write(writeCtx, websocket.MessageText, b)
		}
		if write(map[string]string{"type": "ready"}) != nil {
			return
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		lastVerified := time.Now()
		for {
			select {
			case <-ctx.Done():
				_ = conn.Close(websocket.StatusPolicyViolation, "session ended")
				return
			case <-ticker.C:
				if access.CurrentOrigin(ctx, db, c, origin) != nil {
					_ = conn.Close(websocket.StatusPolicyViolation, "access denied")
					return
				}
				// Recheck the application while the socket is open. A failed
				// verification closes the connection before any further events.
				if time.Since(lastVerified) >= 5*time.Second {
					if access.Introspect(ctx, db, c) != nil {
						_ = conn.Close(websocket.StatusPolicyViolation, "access denied")
						return
					}
					lastVerified = time.Now()
				}
				events, err := s.LiveEvents(ctx, c, seq)
				if err != nil {
					_ = conn.Close(websocket.StatusInternalError, "unavailable")
					return
				}
				for _, e := range events {
					if write(e) != nil {
						return
					}
					seq = e.Sequence
				}
			}
		}
	}
}
