package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

type roomRaceViewer interface {
	RoomRace(ctx context.Context, roomID, userID uuid.UUID) (app.RoomRace, error)
	MarkEquipmentReady(ctx context.Context, roomID, userID uuid.UUID) error
	Results(ctx context.Context, roomID, userID uuid.UUID) (app.RaceResults, error)
}

var _ roomRaceViewer = (*app.RaceService)(nil)

// RaceView is everything the race page needs to draw a participant's race:
// the piece, the lineup (by public name), the pacer and the race's progress.
// SelfID names the caller among the racers.
type RaceView struct {
	RoomID               uuid.UUID       `json:"room_id"`
	SelfID               uuid.UUID       `json:"self_id"`
	RaceID               *uuid.UUID      `json:"race_id"`
	RaceStartsAt         *time.Time      `json:"race_starts_at"`
	ServerTime           time.Time       `json:"server_time"`
	Label                string          `json:"label"`
	TargetMillimeters    int64           `json:"target_millimeters"`
	ActivityType         string          `json:"activity_type"`
	DurationMilliseconds int64           `json:"duration_milliseconds"`
	Racers               []app.RaceRacer `json:"racers"`
	Finished             bool            `json:"finished"`
	Pacer                *app.RacePacer  `json:"pacer"`
}

// RaceStatus is what the race page polls for: who is still connecting, when
// the race starts and, once it has, the race to stream telemetry to.
// ServerTime lets the page align its countdown with the server clock.
// Finished is true once the race has ended, so a reloaded page can show the
// results instead of waiting for a start.
type RaceStatus struct {
	RaceID       *uuid.UUID      `json:"race_id"`
	RaceStartsAt *time.Time      `json:"race_starts_at"`
	ServerTime   time.Time       `json:"server_time"`
	Racers       []app.RaceRacer `json:"racers"`
	Finished     bool            `json:"finished"`
	Pacer        *app.RacePacer  `json:"pacer"`
}

// RacePageHandler serves the race view, collects each racer's equipment
// readiness and reports the race's progress toward its start.
type RacePageHandler struct {
	races roomRaceViewer
	now   func() time.Time
}

// NewRacePageHandler constructs a RacePageHandler.
func NewRacePageHandler(races roomRaceViewer) *RacePageHandler {
	return &RacePageHandler{races: races, now: time.Now}
}

// Race serves a participant's view of a started room's race. A room still in
// its lobby answers 409; a solo session dissolved before its start answers
// 410; someone not in the race (including a racer dropped before the start)
// answers 404.
func (h *RacePageHandler) Race(w http.ResponseWriter, r *http.Request) {
	userID, race, ok := h.roomRace(w, r)
	if !ok {
		return
	}
	racers := race.Racers
	if racers == nil {
		racers = []app.RaceRacer{}
	}
	writeJSON(w, http.StatusOK, RaceView{
		RoomID: race.RoomID, SelfID: userID, RaceID: race.RaceID, RaceStartsAt: race.RaceStartsAt,
		ServerTime: h.now(), Label: race.Label, TargetMillimeters: race.TargetMillimeters,
		ActivityType: race.ActivityType, DurationMilliseconds: race.DurationMilliseconds,
		Racers: racers, Finished: race.Finished, Pacer: race.Pacer,
	})
}

// Status reports the lineup's equipment readiness, the scheduled start once
// every racer is confirmed, and the race ID once the countdown has finished.
func (h *RacePageHandler) Status(w http.ResponseWriter, r *http.Request) {
	_, race, ok := h.roomRace(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, RaceStatus{
		RaceID: race.RaceID, RaceStartsAt: race.RaceStartsAt, ServerTime: h.now(), Racers: race.Racers,
		Finished: race.Finished,
		Pacer:    race.Pacer,
	})
}

// Results reports every participant's outcome of the room's race, by public
// name. A racer dropped before the race gets 404 and a room with no race yet
// gets 409.
func (h *RacePageHandler) Results(w http.ResponseWriter, r *http.Request) {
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
	results, err := h.races.Results(r.Context(), roomID, user.ID)
	if err != nil {
		writeRaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

// Ready records that the caller's race page has loaded and their rowing
// machine is connected.
func (h *RacePageHandler) Ready(w http.ResponseWriter, r *http.Request) {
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
	if err := h.races.MarkEquipmentReady(r.Context(), roomID, user.ID); err != nil {
		writeRaceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// roomRace loads the caller's view of the room's race.
func (h *RacePageHandler) roomRace(w http.ResponseWriter, r *http.Request) (uuid.UUID, app.RoomRace, bool) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return uuid.Nil, app.RoomRace{}, false
	}
	roomID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid room ID")
		return uuid.Nil, app.RoomRace{}, false
	}
	race, err := h.races.RoomRace(r.Context(), roomID, user.ID)
	if err != nil {
		writeRaceError(w, r, err)
		return uuid.Nil, app.RoomRace{}, false
	}
	return user.ID, race, true
}

// removedFromRaceMessage is what the race page shows someone who is not in
// the race. RoomRace cannot tell a racer dropped before the start apart from
// someone who never joined, so it covers both without saying more.
const removedFromRaceMessage = "You're not in this race. If your rowing machine wasn't connected in time, you were removed from it before the start."

// notConnectedMessage is what the race page shows the host of a time trial or
// warmup that never started because their rowing machine was not connected
// (the API answers 410).
const notConnectedMessage = "Your rowing machine wasn't connected, so the session didn't start. Head back to the dashboard and try again once it's connected."

func writeRaceError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := http.StatusInternalServerError, "internal", ""
	switch {
	// Non-participants, including racers dropped for unready equipment, get
	// the same answer as a missing room.
	case errors.Is(err, app.ErrRoomNotFound), errors.Is(err, app.ErrParticipantNotFound):
		status, code, message = http.StatusNotFound, "not_in_race", removedFromRaceMessage
	case errors.Is(err, app.ErrRaceNotStarted):
		status, code, message = http.StatusConflict, "race_not_started", "The race has not started yet."
	case errors.Is(err, app.ErrInvalidPreset):
		status, code, message = http.StatusConflict, "conflict", "This race can no longer run."
	// The solo session is over before it began: nothing will ever start.
	case errors.Is(err, app.ErrSessionNotConnected):
		status, code, message = http.StatusGone, "session_not_connected", notConnectedMessage
	}
	if status == http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "room race request failed", "error", err)
	}
	writeError(w, status, code, message)
}
