package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/auth"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// userServicer defines the subset of app.UserService that SessionHandler requires.
// Accepting an interface makes the handler independently testable.
type userServicer interface {
	ListSessions(ctx context.Context, userID uuid.UUID) ([]db.RefreshToken, error)
	RevokeSession(ctx context.Context, userID, tokenID uuid.UUID) (db.RefreshToken, error)
}

// SessionHandler groups session management HTTP handlers.
type SessionHandler struct {
	users  userServicer
	secure bool
}

// NewSessionHandler constructs a SessionHandler.
func NewSessionHandler(userSvc userServicer, secure bool) *SessionHandler {
	return &SessionHandler{users: userSvc, secure: secure}
}

// Session is one signed-in device as the session list shows it.
type Session struct {
	ID         uuid.UUID  `json:"id"`
	DeviceName *string    `json:"device_name"`
	IPAddress  *string    `json:"ip_address"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	// Current marks the session of the request itself.
	Current bool `json:"current"`
}

func sessionList(r *http.Request, tokens []db.RefreshToken) []Session {
	var presented string
	if cookie, err := r.Cookie("refresh_token"); err == nil {
		presented = cookie.Value
	}
	out := make([]Session, 0, len(tokens))
	for _, t := range tokens {
		s := Session{ID: t.ID, CreatedAt: t.CreatedAt.Time}
		if t.DeviceName.Valid {
			name := t.DeviceName.String
			s.DeviceName = &name
		}
		if t.IpAddress != nil {
			ip := t.IpAddress.String()
			s.IPAddress = &ip
		}
		if t.LastUsedAt.Valid {
			last := t.LastUsedAt.Time
			s.LastUsedAt = &last
		}
		s.Current = presented != "" && auth.CompareTokenHash(presented, t.TokenHash)
		out = append(out, s)
	}
	return out
}

// ListSessions lists the authenticated user's active sessions.
func (h *SessionHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	sessions, err := h.users.ListSessions(r.Context(), user.ID)
	if err != nil {
		slog.ErrorContext(r.Context(), "list sessions", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "")
		return
	}

	writeJSON(w, http.StatusOK, sessionList(r, sessions))
}

// RevokeSession revokes one of the user's sessions. When it is the request's
// own session, the auth cookies are cleared too and signed_out is true, so the
// client knows to send the user to sign in again.
func (h *SessionHandler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	tokenIDStr := r.PathValue("id")
	tokenID, err := uuid.Parse(tokenIDStr)
	if err != nil {
		slog.WarnContext(r.Context(), "revoke session: invalid token id", "token_id", tokenIDStr, "error", err)
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid session ID")
		return
	}

	revoked, err := h.users.RevokeSession(r.Context(), user.ID, tokenID)
	if err != nil {
		if errors.Is(err, app.ErrForbidden) || errors.Is(err, app.ErrTokenNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "")
			return
		}
		slog.ErrorContext(r.Context(), "revoke session", "user_id", user.ID, "token_id", tokenID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "")
		return
	}

	// The JWT stays technically valid until it expires, but clearing the
	// cookies stops this browser from continuing on a revoked session.
	if cookie, cookieErr := r.Cookie("refresh_token"); cookieErr == nil {
		if auth.CompareTokenHash(cookie.Value, revoked.TokenHash) {
			clearAuthCookies(w, h.secure)
			writeJSON(w, http.StatusOK, map[string]bool{"signed_out": true})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"signed_out": false})
}
