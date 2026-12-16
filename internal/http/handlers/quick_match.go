package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// quickMatchServicer is the subset needed by the HTTP endpoints.
type quickMatchServicer interface {
	Enqueue(context.Context, uuid.UUID, uuid.UUID) error
	Leave(context.Context, uuid.UUID, uuid.UUID) error
	Match(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, string, error)
}

var _ quickMatchServicer = (*app.QuickMatchService)(nil)

type QuickMatchHandler struct {
	quickMatch quickMatchServicer
}

func NewQuickMatchHandler(svc quickMatchServicer) *QuickMatchHandler {
	return &QuickMatchHandler{quickMatch: svc}
}

func (h *QuickMatchHandler) Enqueue(w http.ResponseWriter, r *http.Request) {
	userID, presetID, ok := quickMatchIdentity(w, r)
	if !ok {
		return
	}
	if err := h.quickMatch.Enqueue(r.Context(), userID, presetID); err != nil {
		writeQuickMatchError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (h *QuickMatchHandler) Leave(w http.ResponseWriter, r *http.Request) {
	userID, presetID, ok := quickMatchIdentity(w, r)
	if !ok {
		return
	}
	if err := h.quickMatch.Leave(r.Context(), userID, presetID); err != nil {
		writeQuickMatchError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Match is a client-driven retry: 202 while waiting, 201 with the room id and join code.
func (h *QuickMatchHandler) Match(w http.ResponseWriter, r *http.Request) {
	userID, presetID, ok := quickMatchIdentity(w, r)
	if !ok {
		return
	}
	roomID, code, err := h.quickMatch.Match(r.Context(), userID, presetID)
	if err != nil {
		writeQuickMatchError(w, r, err)
		return
	}
	if code == "" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"room_id": roomID.String(), "join_code": code})
}

func quickMatchIdentity(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return uuid.Nil, uuid.Nil, false
	}
	var req presetRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return uuid.Nil, uuid.Nil, false
	}
	presetID, err := uuid.Parse(req.PresetID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_preset", "Invalid preset ID")
		return uuid.Nil, uuid.Nil, false
	}
	return user.ID, presetID, true
}

func writeQuickMatchError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, app.ErrNotQueued):
		status = http.StatusNotFound
	case errors.Is(err, app.ErrAlreadyQueued), errors.Is(err, app.ErrInvalidPreset),
		errors.Is(err, app.ErrRoomFull), errors.Is(err, app.ErrAlreadyParticipant),
		errors.Is(err, app.ErrRoomNotJoinable):
		status = http.StatusConflict
	}
	if status == http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "quick match operation failed", "error", err)
	}
	writeError(w, status, errorCode(status), "")
}

// presetRequest names a race preset ("race type" on the wire, see ADR 0004).
type presetRequest struct {
	PresetID string `json:"race_type_id"`
}
