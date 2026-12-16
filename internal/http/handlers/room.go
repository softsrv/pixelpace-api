package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// roomServicer defines the subset of app.RoomService that RoomHandler requires.
type roomServicer interface {
	CreateRoom(ctx context.Context, hostUserID, presetID uuid.UUID, activityType string, warmupMinutes *int32) (uuid.UUID, string, error)
	JoinRoom(ctx context.Context, userID uuid.UUID, joinCode string) (uuid.UUID, error)
	Roster(ctx context.Context, callerUserID, roomID uuid.UUID) (app.RoomRoster, error)
	LeaveRoom(ctx context.Context, userID, roomID uuid.UUID) error
	KickParticipant(ctx context.Context, callerUserID, roomID, targetUserID uuid.UUID) error
	MarkReady(ctx context.Context, userID, roomID uuid.UUID) error
	StartRace(ctx context.Context, callerUserID, roomID uuid.UUID) error
	ResetCountdown(ctx context.Context, roomID uuid.UUID) error
}

var _ roomServicer = (*app.RoomService)(nil)

// raceBeginner runs a started room's countdown and creates its race.
type raceBeginner interface {
	Begin(ctx context.Context, roomID uuid.UUID) (db.Activity, error)
	Run(ctx context.Context, raceID uuid.UUID) error
}

// raceResumer lists races left unfinished, e.g. by a restart, so their Run
// can be relaunched.
type raceResumer interface {
	UnfinishedRaces(ctx context.Context) ([]uuid.UUID, error)
}

var (
	_ raceBeginner = (*app.RaceService)(nil)
	_ raceResumer  = (*app.RaceService)(nil)
)

// resetCountdownTimeout bounds returning a room to waiting after a failed begin.
const resetCountdownTimeout = 10 * time.Second

// RoomHandler groups the room lifecycle HTTP handlers.
type RoomHandler struct {
	ctx      context.Context
	room     roomServicer
	beginner raceBeginner
	// background tracks race begins still running after their start request.
	background sync.WaitGroup
}

// NewRoomHandler constructs a RoomHandler.
func NewRoomHandler(ctx context.Context, roomSvc roomServicer, beginner raceBeginner) *RoomHandler {
	if ctx == nil {
		ctx = context.Background()
	}
	return &RoomHandler{ctx: ctx, room: roomSvc, beginner: beginner}
}

// Wait blocks until every race begin launched by Create or Start has finished.
func (h *RoomHandler) Wait() {
	h.background.Wait()
}

// ResumeRaces relaunches Run, on the handler's lifetime, for every race left
// in progress when the server last stopped, so those races still finalize.
// It does nothing when the beginner cannot list unfinished races.
func (h *RoomHandler) ResumeRaces() error {
	resumer, ok := h.beginner.(raceResumer)
	if !ok {
		return nil
	}
	ids, err := resumer.UnfinishedRaces(h.ctx)
	if err != nil {
		return err
	}
	for _, raceID := range ids {
		h.background.Add(1)
		go func() {
			defer h.background.Done()
			h.runRace(h.ctx, uuid.Nil, raceID)
		}()
	}
	return nil
}

type createRoomRequest struct {
	ActivityType string `json:"activity_type"`
	PresetID     string `json:"race_type_id"`
	// Minutes is a warmup's length, as typed: parsed strictly by the service.
	Minutes string `json:"minutes"`
}

// CreatedRoom answers a room's creation. A race waits in its lobby; a time
// trial or warmup has none and begins at once, so the host goes straight to
// the race page.
type CreatedRoom struct {
	RoomID       uuid.UUID `json:"room_id"`
	JoinCode     string    `json:"join_code"`
	ActivityType string    `json:"activity_type"`
}

func (h *RoomHandler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	var req createRoomRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	activityType := req.ActivityType
	switch activityType {
	case app.ActivityTypeRace, app.ActivityTypeTimeTrial, app.ActivityTypeWarmup:
	default:
		writeRoomError(w, r, app.ErrInvalidActivityType)
		return
	}
	// A warmup has no distance: its length is the only choice, parsed here
	// strictly and the preset left to the service.
	var presetID uuid.UUID
	var warmupMinutes *int32
	if activityType == app.ActivityTypeWarmup {
		minutes, err := app.ParseWarmupMinutes(req.Minutes)
		if err != nil {
			writeRoomError(w, r, err)
			return
		}
		warmupMinutes = &minutes
	} else {
		var err error
		presetID, err = uuid.Parse(req.PresetID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_preset", "Invalid preset ID")
			return
		}
	}
	roomID, code, err := h.room.CreateRoom(r.Context(), user.ID, presetID, activityType, warmupMinutes)
	if err != nil {
		writeRoomError(w, r, err)
		return
	}
	if activityType != app.ActivityTypeRace {
		// A solo session has no lobby: CreateRoom left it counting down, so
		// its race begins now.
		h.beginInBackground(r.Context(), roomID)
	}
	writeJSON(w, http.StatusCreated, CreatedRoom{RoomID: roomID, JoinCode: code, ActivityType: activityType})
}

type joinRoomRequest struct {
	JoinCode string `json:"join_code"`
}

// Join joins the caller to the room with the given join code. Rejoining a
// room already joined succeeds too; either way the answer names the room.
func (h *RoomHandler) Join(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	var req joinRoomRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.JoinCode))
	if code == "" {
		writeError(w, http.StatusBadRequest, "join_code_required", "Join code is required")
		return
	}
	roomID, err := h.room.JoinRoom(r.Context(), user.ID, code)
	if err != nil && (!errors.Is(err, app.ErrAlreadyParticipant) || roomID == uuid.Nil) {
		writeRoomError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"room_id": roomID.String(), "join_code": code})
}

// Roster serves the room's participants to a member; a non-member gets 404.
func (h *RoomHandler) Roster(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	roomID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid room ID")
		return
	}
	roster, err := h.room.Roster(r.Context(), user.ID, roomID)
	if err != nil {
		writeRoomError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, roster)
}

func (h *RoomHandler) Leave(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	roomID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid room ID")
		return
	}
	if err := h.room.LeaveRoom(r.Context(), user.ID, roomID); err != nil {
		writeRoomError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *RoomHandler) Kick(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	roomID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid room ID")
		return
	}
	var req struct {
		TargetUserID string `json:"target_user_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	targetID, err := uuid.Parse(req.TargetUserID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid target user ID")
		return
	}
	if err := h.room.KickParticipant(r.Context(), user.ID, roomID, targetID); err != nil {
		writeRoomError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *RoomHandler) MarkReady(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	roomID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid room ID")
		return
	}
	if err := h.room.MarkReady(r.Context(), user.ID, roomID); err != nil {
		writeRoomError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *RoomHandler) Start(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	roomID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid room ID")
		return
	}
	if err := h.room.StartRace(r.Context(), user.ID, roomID); err != nil {
		writeRoomError(w, r, err)
		return
	}
	h.beginInBackground(r.Context(), roomID)
	// The host goes straight to the race page; guests follow from the lobby.
	w.WriteHeader(http.StatusNoContent)
}

// beginInBackground begins a counting-down room's race outside the request.
// The countdown outlives the request, so begin runs on a context the response
// does not cancel; it is cancelled when the handler's lifetime ends. A failed
// begin returns the room to waiting.
func (h *RoomHandler) beginInBackground(reqCtx context.Context, roomID uuid.UUID) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(reqCtx))
	stop := context.AfterFunc(h.ctx, cancel)
	h.background.Add(1)
	go func() {
		defer h.background.Done()
		defer stop()
		h.beginRace(ctx, roomID)
	}()
}

func (h *RoomHandler) beginRace(ctx context.Context, roomID uuid.UUID) {
	race, err := h.beginner.Begin(ctx, roomID)
	if err != nil {
		if errors.Is(err, app.ErrNoRacersReady) {
			// Begin dissolved the room; there is no lobby to return to. The
			// host's race page reads the dissolved room and says why.
			slog.InfoContext(ctx, "race abandoned: no racer was ready", "room_id", roomID, "error", err)
			return
		}
		slog.ErrorContext(ctx, "race begin failed", "room_id", roomID, "error", err)
		resetCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), resetCountdownTimeout)
		defer cancel()
		if err := h.room.ResetCountdown(resetCtx, roomID); err != nil {
			slog.ErrorContext(resetCtx, "room countdown reset failed", "room_id", roomID, "error", err)
		}
		return
	}
	h.runRace(ctx, roomID, race.ID)
}

// runRace watches a race until it is finalized or ctx ends.
func (h *RoomHandler) runRace(ctx context.Context, roomID, raceID uuid.UUID) {
	if err := h.beginner.Run(ctx, raceID); err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "race run failed", "room_id", roomID, "race_id", raceID, "error", err)
		}
	}
}

// Messages a player sees when a room cannot be joined or shown.
const (
	roomNotFoundMessage    = "We couldn't find that race. Check the link or code and try again."
	roomFullMessage        = "That race is full."
	roomNotJoinableMessage = "This race is no longer open to join."
	roomNotReadyMessage    = "Every racer must be ready, and a race needs at least one other rower."
	roomConflictMessage    = "The room changed. Refresh and try again."
)

func writeRoomError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := http.StatusInternalServerError, "internal", ""
	switch {
	case errors.Is(err, app.ErrRoomNotFound), errors.Is(err, app.ErrParticipantNotFound):
		status, code, message = http.StatusNotFound, "room_not_found", roomNotFoundMessage
	case errors.Is(err, app.ErrNotHost):
		status, code, message = http.StatusForbidden, "not_host", "Only the host can do that."
	case errors.Is(err, app.ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, app.ErrInvalidActivityType):
		status, code, message = http.StatusBadRequest, "invalid_activity_type", "Choose a race, time trial or warmup."
	case errors.Is(err, app.ErrInvalidWarmupMinutes):
		// The message names the rule, so the player sees what to fix. It is the
		// sentinel's own text, never err's, which may carry wrapped detail.
		status, code, message = http.StatusBadRequest, "invalid_warmup_minutes", app.ErrInvalidWarmupMinutes.Error()
	case errors.Is(err, app.ErrRoomFull):
		status, code, message = http.StatusConflict, "room_full", roomFullMessage
	case errors.Is(err, app.ErrRoomNotJoinable):
		status, code, message = http.StatusConflict, "room_not_joinable", roomNotJoinableMessage
	case errors.Is(err, app.ErrAlreadyParticipant):
		status, code, message = http.StatusConflict, "already_participant", "You are already in this race."
	case errors.Is(err, app.ErrNotAllReady), errors.Is(err, app.ErrNotEnoughParticipants):
		status, code, message = http.StatusConflict, "not_ready", roomNotReadyMessage
	case errors.Is(err, app.ErrInvalidStatusTransition), errors.Is(err, app.ErrParticipantReady),
		errors.Is(err, app.ErrInvalidPreset):
		status, code, message = http.StatusConflict, "conflict", roomConflictMessage
	}
	if status == http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "room operation failed", "error", err)
	}
	writeError(w, status, code, message)
}
