package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
	"github.com/softsrv/pixelpace-api/internal/users"
)

type profileAuthServicer interface {
	ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error
}

type profileUserServicer interface {
	DeleteAccount(ctx context.Context, userID uuid.UUID) error
	SetDisplayName(ctx context.Context, userID uuid.UUID, name string) error
}

// ProfileHandler serves the signed-in user's own account.
type ProfileHandler struct {
	auth            profileAuthServicer
	users           profileUserServicer
	secure          bool
	concept2Enabled bool
	devMode         bool
}

// NewProfileHandler constructs a ProfileHandler.
func NewProfileHandler(authSvc profileAuthServicer, userSvc profileUserServicer, secure bool) *ProfileHandler {
	return &ProfileHandler{auth: authSvc, users: userSvc, secure: secure}
}

// SetConcept2Enabled reports (true) or hides (false, the default) the
// Concept2 Logbook integration in /me. It is false when Concept2 is not
// configured.
func (h *ProfileHandler) SetConcept2Enabled(enabled bool) {
	h.concept2Enabled = enabled
}

// SetDevMode reports whether the API runs outside production, so clients can
// offer development-only tools such as the rowing machine simulator.
func (h *ProfileHandler) SetDevMode(devMode bool) {
	h.devMode = devMode
}

// MeResponse is the signed-in user's own account. It is the only payload that
// carries the user's email address, and only ever to that user.
type MeResponse struct {
	ID              uuid.UUID `json:"id"`
	Email           string    `json:"email"`
	DisplayName     *string   `json:"display_name"`
	EmailVerified   bool      `json:"email_verified"`
	CreatedAt       time.Time `json:"created_at"`
	Concept2Enabled bool      `json:"concept2_enabled"`
	DevMode         bool      `json:"dev_mode"`
}

func (h *ProfileHandler) meResponse(user db.User) MeResponse {
	me := MeResponse{
		ID:              user.ID,
		Email:           user.Email,
		EmailVerified:   user.EmailVerified,
		CreatedAt:       user.CreatedAt.Time,
		Concept2Enabled: h.concept2Enabled,
		DevMode:         h.devMode,
	}
	if user.DisplayName.Valid {
		name := user.DisplayName.String
		me.DisplayName = &name
	}
	return me
}

// Me returns the signed-in user's account.
func (h *ProfileHandler) Me(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	writeJSON(w, http.StatusOK, h.meResponse(user))
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
	ConfirmPassword string `json:"confirm_password"`
}

// ChangePassword sets a new password. 204 on success; 422 with the reason
// when the current password is wrong or the new one is refused.
func (h *ProfileHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	var req changePasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}

	if req.NewPassword != req.ConfirmPassword {
		writeError(w, http.StatusUnprocessableEntity, "password_mismatch", "New passwords do not match")
		return
	}

	if err := h.auth.ChangePassword(r.Context(), user.ID, req.CurrentPassword, req.NewPassword); err != nil {
		slog.WarnContext(r.Context(), "change password failed", "user_id", user.ID, "error", err)
		if errors.Is(err, app.ErrInvalidCredentials) {
			writeError(w, http.StatusUnprocessableEntity, "invalid_current_password", "Current password is incorrect")
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "password_refused", err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

type displayNameRequest struct {
	DisplayName string `json:"display_name"`
}

// SetDisplayName updates the user's public name. 200 with the updated
// account; 422 with the reason when the name is refused or taken.
func (h *ProfileHandler) SetDisplayName(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	var req displayNameRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	displayName := strings.TrimSpace(req.DisplayName)

	if err := h.users.SetDisplayName(r.Context(), user.ID, displayName); err != nil {
		switch {
		case errors.Is(err, app.ErrDisplayNameTaken):
			writeError(w, http.StatusUnprocessableEntity, "display_name_taken", err.Error())
		case errors.Is(err, users.ErrDisplayNameEmpty),
			errors.Is(err, users.ErrDisplayNameTooShort),
			errors.Is(err, users.ErrDisplayNameTooLong),
			errors.Is(err, users.ErrDisplayNameLooksLikeEmail),
			errors.Is(err, users.ErrDisplayNameInvalidChars):
			writeError(w, http.StatusUnprocessableEntity, "display_name_invalid", err.Error())
		default:
			slog.ErrorContext(r.Context(), "set display name", "user_id", user.ID, "error", err)
			writeError(w, http.StatusInternalServerError, "internal", "Failed to update display name. Please try again.")
		}
		return
	}

	user.DisplayName.String, user.DisplayName.Valid = displayName, true
	writeJSON(w, http.StatusOK, h.meResponse(user))
}

// DeleteAccount permanently deletes the authenticated user's account and
// clears the session cookies.
func (h *ProfileHandler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	if err := h.users.DeleteAccount(r.Context(), user.ID); err != nil {
		slog.ErrorContext(r.Context(), "delete account", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "Failed to delete account. Please try again.")
		return
	}

	clearAuthCookies(w, h.secure)
	w.WriteHeader(http.StatusNoContent)
}
