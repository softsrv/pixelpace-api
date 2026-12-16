package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// friendServicer is the subset of FriendService used by the HTTP handlers.
type friendServicer interface {
	Send(context.Context, uuid.UUID, uuid.UUID) (db.FriendRequest, error)
	Accept(context.Context, uuid.UUID, uuid.UUID) error
	Reject(context.Context, uuid.UUID, uuid.UUID) error
	ListFriends(context.Context, uuid.UUID) ([]uuid.UUID, error)
	ListFriendEntries(context.Context, uuid.UUID) ([]app.PublicPlayer, error)
	ListRequests(context.Context, uuid.UUID) (app.FriendRequests, error)
}

// FriendHandler groups friend request and friendship HTTP handlers.
type FriendHandler struct {
	friends friendServicer
}

// NewFriendHandler constructs a FriendHandler.
func NewFriendHandler(friendSvc friendServicer) *FriendHandler {
	return &FriendHandler{friends: friendSvc}
}

// Send creates a request from the authenticated user to the form recipient_id.
func (h *FriendHandler) Send(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	var req struct {
		RecipientID string `json:"recipient_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	recipientID, err := uuid.Parse(req.RecipientID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid recipient ID")
		return
	}
	request, err := h.friends.Send(r.Context(), user.ID, recipientID)
	if err != nil {
		friendError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, request)
}

// Accept accepts a request on behalf of its authenticated recipient.
func (h *FriendHandler) Accept(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, h.friends.Accept)
}

// Reject rejects a request on behalf of its authenticated recipient.
func (h *FriendHandler) Reject(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, h.friends.Reject)
}

func (h *FriendHandler) decide(w http.ResponseWriter, r *http.Request, decide func(context.Context, uuid.UUID, uuid.UUID) error) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	requestID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid request ID")
		return
	}
	if err := decide(r.Context(), user.ID, requestID); err != nil {
		friendError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListFriends returns the authenticated user's friends as JSON.
func (h *FriendHandler) ListFriends(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	friends, err := h.friends.ListFriendEntries(r.Context(), user.ID)
	if err != nil {
		friendError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, friends)
}

// ListRequests returns the authenticated user's incoming and outgoing pending friend requests.
func (h *FriendHandler) ListRequests(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	requests, err := h.friends.ListRequests(r.Context(), user.ID)
	if err != nil {
		friendError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, requests)
}

func friendError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, app.ErrNotRecipient), errors.Is(err, app.ErrForbidden), errors.Is(err, app.ErrNoSuchRequest):
		// Mask ownership failures so they do not disclose a request's existence.
		writeError(w, http.StatusNotFound, "not_found", "")
	case errors.Is(err, app.ErrAlreadyFriends), errors.Is(err, app.ErrRequestPending), errors.Is(err, app.ErrCooldownActive):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	default:
		slog.ErrorContext(r.Context(), "friend operation", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "")
	}
}
