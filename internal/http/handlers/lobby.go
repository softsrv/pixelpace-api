package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// lobbyServicer defines the subset of app.RoomService that LobbyHandler requires.
type lobbyServicer interface {
	Lobby(ctx context.Context, callerUserID, roomID uuid.UUID) (app.RoomLobby, error)
	PresetOptions(ctx context.Context) ([]app.PresetOption, error)
	ChangePreset(ctx context.Context, callerUserID, roomID, presetID uuid.UUID) error
	MarkUnready(ctx context.Context, userID, roomID uuid.UUID) error
	InviteFriend(ctx context.Context, inviterUserID, roomID, inviteeUserID uuid.UUID) error
	PendingInvites(ctx context.Context, userID uuid.UUID) ([]app.RoomInvite, error)
	AcceptInvite(ctx context.Context, userID, inviteID uuid.UUID) (uuid.UUID, error)
	DeclineInvite(ctx context.Context, userID, inviteID uuid.UUID) error
}

var _ lobbyServicer = (*app.RoomService)(nil)

// LobbyHandler serves a room before its race (its lobby, preset choice and
// invites) and the presets a room can be created with.
type LobbyHandler struct {
	rooms   lobbyServicer
	baseURL string
}

// NewLobbyHandler constructs a LobbyHandler. baseURL is the web app's public
// origin, which prefixes shareable join links.
func NewLobbyHandler(rooms lobbyServicer, baseURL string) *LobbyHandler {
	return &LobbyHandler{rooms: rooms, baseURL: strings.TrimRight(baseURL, "/")}
}

// Lobby is a room's lobby as its participants see it. Status is the room's
// status: "waiting" while it gathers racers; "counting_down", "in_progress"
// or "finished" once its race has started, when participants belong on the
// race page instead.
type Lobby struct {
	RoomID       uuid.UUID             `json:"room_id"`
	Status       string                `json:"status"`
	Started      bool                  `json:"started"`
	JoinCode     string                `json:"join_code"`
	JoinURL      string                `json:"join_url"`
	PresetID     uuid.UUID             `json:"race_type_id"`
	RaceLabel    string                `json:"race_label"`
	ActivityType string                `json:"activity_type"`
	Participants []app.RoomRosterEntry `json:"participants"`
	InvitedIDs   []uuid.UUID           `json:"invited_user_ids"`
	IsHost       bool                  `json:"is_host"`
	SelfReady    bool                  `json:"self_ready"`
	CanStart     bool                  `json:"can_start"`
}

// RaceType is a preset a room can be created with ("race type" on the wire,
// see ADR 0004).
type RaceType struct {
	ID                uuid.UUID `json:"id"`
	Label             string    `json:"label"`
	TargetMillimeters int64     `json:"target_millimeters"`
}

// RaceTypes lists the presets and the bounds of a warmup's length.
type RaceTypes struct {
	RaceTypes        []RaceType `json:"race_types"`
	WarmupMinutesMin int        `json:"warmup_minutes_min"`
	WarmupMinutesMax int        `json:"warmup_minutes_max"`
}

// Invite is a pending room invite for the invitee.
type Invite struct {
	ID        uuid.UUID        `json:"id"`
	RoomID    uuid.UUID        `json:"room_id"`
	RaceLabel string           `json:"race_label"`
	Inviter   app.PublicPlayer `json:"inviter"`
}

// Lobby serves a room's lobby to one of its participants. Clients poll it:
// once Started is true the race page takes over.
func (h *LobbyHandler) Lobby(w http.ResponseWriter, r *http.Request) {
	user, roomID, ok := lobbyRequest(w, r)
	if !ok {
		return
	}
	lobby, err := h.rooms.Lobby(r.Context(), user, roomID)
	if err != nil {
		writeRoomError(w, r, err)
		return
	}
	invited := make([]uuid.UUID, 0, len(lobby.InvitedIDs))
	for id, ok := range lobby.InvitedIDs {
		if ok {
			invited = append(invited, id)
		}
	}
	participants := lobby.Participants
	if participants == nil {
		participants = []app.RoomRosterEntry{}
	}
	writeJSON(w, http.StatusOK, Lobby{
		RoomID:       lobby.RoomID,
		Status:       lobby.Status,
		Started:      started(lobby.Status),
		JoinCode:     lobby.JoinCode,
		JoinURL:      h.baseURL + "/join/" + url.PathEscape(lobby.JoinCode),
		PresetID:     lobby.PresetID,
		RaceLabel:    lobby.RaceLabel,
		ActivityType: lobby.ActivityType,
		Participants: participants,
		InvitedIDs:   invited,
		IsHost:       lobby.IsHost,
		SelfReady:    lobby.SelfReady,
		CanStart:     lobby.CanStart,
	})
}

// ChangePreset lets the host pick the race; every guest must ready up again.
func (h *LobbyHandler) ChangePreset(w http.ResponseWriter, r *http.Request) {
	user, roomID, ok := lobbyRequest(w, r)
	if !ok {
		return
	}
	var req presetRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	presetID, err := uuid.Parse(req.PresetID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_preset", "Invalid preset ID")
		return
	}
	if err := h.rooms.ChangePreset(r.Context(), user, roomID, presetID); err != nil {
		writeRoomError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MarkUnready withdraws the caller's ready flag.
func (h *LobbyHandler) MarkUnready(w http.ResponseWriter, r *http.Request) {
	user, roomID, ok := lobbyRequest(w, r)
	if !ok {
		return
	}
	if err := h.rooms.MarkUnready(r.Context(), user, roomID); err != nil {
		writeRoomError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Invite invites a friend to the room.
func (h *LobbyHandler) Invite(w http.ResponseWriter, r *http.Request) {
	user, roomID, ok := lobbyRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		UserID string `json:"user_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	friendID, err := uuid.Parse(req.UserID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid user ID")
		return
	}
	if err := h.rooms.InviteFriend(r.Context(), user, roomID, friendID); err != nil {
		writeRoomError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RaceTypes lists the presets a room can be created with.
func (h *LobbyHandler) RaceTypes(w http.ResponseWriter, r *http.Request) {
	presets, err := h.rooms.PresetOptions(r.Context())
	if err != nil {
		writeRoomError(w, r, err)
		return
	}
	out := RaceTypes{
		RaceTypes:        make([]RaceType, 0, len(presets)),
		WarmupMinutesMin: app.MinWarmupMinutes,
		WarmupMinutesMax: app.MaxWarmupMinutes,
	}
	for _, p := range presets {
		out.RaceTypes = append(out.RaceTypes, RaceType{ID: p.ID, Label: p.Label, TargetMillimeters: p.TargetMillimeters})
	}
	writeJSON(w, http.StatusOK, out)
}

// Invites lists the caller's pending room invites.
func (h *LobbyHandler) Invites(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	invites, err := h.rooms.PendingInvites(r.Context(), user.ID)
	if err != nil {
		writeRoomError(w, r, err)
		return
	}
	out := make([]Invite, 0, len(invites))
	for _, inv := range invites {
		out = append(out, Invite{ID: inv.ID, RoomID: inv.RoomID, RaceLabel: inv.RaceLabel, Inviter: inv.Inviter})
	}
	writeJSON(w, http.StatusOK, out)
}

// AcceptInvite joins the invite's room and names it.
func (h *LobbyHandler) AcceptInvite(w http.ResponseWriter, r *http.Request) {
	user, inviteID, ok := lobbyRequest(w, r)
	if !ok {
		return
	}
	roomID, err := h.rooms.AcceptInvite(r.Context(), user, inviteID)
	if err != nil {
		writeRoomError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"room_id": roomID.String()})
}

// DeclineInvite discards one of the caller's invites. Declining an invite to
// a room that no longer exists succeeds.
func (h *LobbyHandler) DeclineInvite(w http.ResponseWriter, r *http.Request) {
	user, inviteID, ok := lobbyRequest(w, r)
	if !ok {
		return
	}
	if err := h.rooms.DeclineInvite(r.Context(), user, inviteID); err != nil && !errors.Is(err, app.ErrRoomNotFound) {
		writeRoomError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// lobbyRequest reads the authenticated user and the {id} path value.
func lobbyRequest(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid ID")
		return uuid.Nil, uuid.Nil, false
	}
	return user.ID, id, true
}

// started reports whether a room's race is underway or over, so its
// participants belong on the race page.
func started(status string) bool {
	switch status {
	case "counting_down", "in_progress", "finished":
		return true
	}
	return false
}
