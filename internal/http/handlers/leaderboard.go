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

type leaderboardServicer interface {
	Leaderboard(context.Context, string, string, string, uuid.UUID, uuid.UUID) ([]app.LeaderboardRow, error)
}

// LeaderboardHandler serves personal-best rankings.
type LeaderboardHandler struct {
	leaderboard leaderboardServicer
}

// NewLeaderboardHandler constructs a LeaderboardHandler.
func NewLeaderboardHandler(svc leaderboardServicer) *LeaderboardHandler {
	return &LeaderboardHandler{leaderboard: svc}
}

// Leaderboard serves JSON for race_type, scope (global/friends), window
// (all-time/month/week), and activity (race/time-trial), falling back to mode.
// They default to global, all-time, and race.
func (h *LeaderboardHandler) Leaderboard(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	query := r.URL.Query()
	presetID, err := uuid.Parse(query.Get("race_type"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_filter", "Unknown leaderboard filter")
		return
	}
	activity := query.Get("activity")
	if activity == "" {
		activity = query.Get("mode")
	}
	if activity == "" {
		activity = "race"
	}
	scope, window := query.Get("scope"), query.Get("window")
	if scope == "" {
		scope = "global"
	}
	if window == "" {
		window = "all-time"
	}
	rows, err := h.leaderboard.Leaderboard(r.Context(), scope, window, activity, presetID, user.ID)
	if err != nil {
		if errors.Is(err, app.ErrInvalidLeaderboardFilter) {
			writeError(w, http.StatusBadRequest, "invalid_filter", "Unknown leaderboard filter")
			return
		}
		slog.ErrorContext(r.Context(), "leaderboard", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "")
		return
	}
	if rows == nil {
		rows = []app.LeaderboardRow{}
	}
	writeJSON(w, http.StatusOK, rows)
}
