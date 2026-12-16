package handlers_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/handlers"
)

type stubLobbyService struct {
	lobbyFn       func(ctx context.Context, caller, roomID uuid.UUID) (app.RoomLobby, error)
	presetsFn     func(ctx context.Context) ([]app.PresetOption, error)
	changeTypeFn  func(ctx context.Context, caller, roomID, presetID uuid.UUID) error
	unreadyFn     func(ctx context.Context, userID, roomID uuid.UUID) error
	joinFn        func(ctx context.Context, userID uuid.UUID, code string) (uuid.UUID, error)
	inviteFn      func(ctx context.Context, inviter, roomID, invitee uuid.UUID) error
	pendingFn     func(ctx context.Context, userID uuid.UUID) ([]app.RoomInvite, error)
	acceptFn      func(ctx context.Context, userID, inviteID uuid.UUID) (uuid.UUID, error)
	declineFn     func(ctx context.Context, userID, inviteID uuid.UUID) error
	listFriendsFn func(ctx context.Context, userID uuid.UUID) ([]app.PublicPlayer, error)
}

func (s *stubLobbyService) Lobby(ctx context.Context, caller, roomID uuid.UUID) (app.RoomLobby, error) {
	return s.lobbyFn(ctx, caller, roomID)
}
func (s *stubLobbyService) PresetOptions(ctx context.Context) ([]app.PresetOption, error) {
	return s.presetsFn(ctx)
}
func (s *stubLobbyService) ChangePreset(ctx context.Context, caller, roomID, presetID uuid.UUID) error {
	return s.changeTypeFn(ctx, caller, roomID, presetID)
}
func (s *stubLobbyService) MarkUnready(ctx context.Context, userID, roomID uuid.UUID) error {
	return s.unreadyFn(ctx, userID, roomID)
}
func (s *stubLobbyService) JoinRoom(ctx context.Context, userID uuid.UUID, code string) (uuid.UUID, error) {
	return s.joinFn(ctx, userID, code)
}
func (s *stubLobbyService) InviteFriend(ctx context.Context, inviter, roomID, invitee uuid.UUID) error {
	return s.inviteFn(ctx, inviter, roomID, invitee)
}
func (s *stubLobbyService) PendingInvites(ctx context.Context, userID uuid.UUID) ([]app.RoomInvite, error) {
	return s.pendingFn(ctx, userID)
}
func (s *stubLobbyService) AcceptInvite(ctx context.Context, userID, inviteID uuid.UUID) (uuid.UUID, error) {
	return s.acceptFn(ctx, userID, inviteID)
}
func (s *stubLobbyService) DeclineInvite(ctx context.Context, userID, inviteID uuid.UUID) error {
	return s.declineFn(ctx, userID, inviteID)
}
func (s *stubLobbyService) ListFriendEntries(ctx context.Context, userID uuid.UUID) ([]app.PublicPlayer, error) {
	return s.listFriendsFn(ctx, userID)
}

var lobbyUser = db.User{ID: uuid.MustParse("01950000-0000-7000-8000-0000000000b1"), Email: "host@example.com", EmailVerified: true}

func serveLobby(t *testing.T, svc *stubLobbyService, method, path string, pathValues map[string]string, body any,
	endpoint func(*handlers.LobbyHandler, http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	h := handlers.NewLobbyHandler(svc, "https://pixelpace.test/")
	req := jsonRequest(t, method, path, body)
	for k, v := range pathValues {
		req.SetPathValue(k, v)
	}
	return serveAuthenticated(t, lobbyUser, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { endpoint(h, w, r) }), req)
}

func waitingLobby(roomID uuid.UUID) app.RoomLobby {
	guest := uuid.MustParse("01950000-0000-7000-8000-0000000000b2")
	return app.RoomLobby{
		RoomID: roomID, Status: "waiting", JoinCode: "ABC234", RaceLabel: "2000m", IsHost: true, CanStart: true,
		Participants: []app.RoomRosterEntry{
			{PublicPlayer: app.PublicPlayer{UserID: lobbyUser.ID, Name: "Hosty"}, Host: true},
			{PublicPlayer: app.PublicPlayer{UserID: guest, Name: "Guesty"}, Ready: true},
		},
		InvitedIDs: map[uuid.UUID]bool{uuid.MustParse("01950000-0000-7000-8000-0000000000b3"): true},
	}
}

func TestLobbyReportsJoinLinkRosterAndInvites(t *testing.T) {
	roomID := uuid.New()
	svc := &stubLobbyService{
		lobbyFn: func(_ context.Context, caller, gotRoom uuid.UUID) (app.RoomLobby, error) {
			if caller != lobbyUser.ID || gotRoom != roomID {
				t.Errorf("Lobby(%s, %s)", caller, gotRoom)
			}
			return waitingLobby(roomID), nil
		},
	}
	rr := serveLobby(t, svc, http.MethodGet, "/rooms/"+roomID.String()+"/lobby", map[string]string{"id": roomID.String()}, nil, (*handlers.LobbyHandler).Lobby)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%q", rr.Code, rr.Body.String())
	}
	lobby := decodeJSON[handlers.Lobby](t, rr)
	if lobby.JoinURL != "https://pixelpace.test/join/ABC234" || lobby.JoinCode != "ABC234" || lobby.RaceLabel != "2000m" {
		t.Errorf("lobby = %+v", lobby)
	}
	if lobby.Status != "waiting" || lobby.Started || !lobby.IsHost || !lobby.CanStart {
		t.Errorf("lobby state = %+v", lobby)
	}
	if len(lobby.Participants) != 2 || lobby.Participants[0].Name != "Hosty" || !lobby.Participants[0].Host || !lobby.Participants[1].Ready {
		t.Errorf("participants = %+v", lobby.Participants)
	}
	if len(lobby.InvitedIDs) != 1 || lobby.InvitedIDs[0] != uuid.MustParse("01950000-0000-7000-8000-0000000000b3") {
		t.Errorf("invited = %v", lobby.InvitedIDs)
	}
	if strings.Contains(rr.Body.String(), "@") {
		t.Errorf("lobby leaked an email: %s", rr.Body.String())
	}
}

func TestLobbyReportsStartedRooms(t *testing.T) {
	roomID := uuid.New()
	for status, started := range map[string]bool{"waiting": false, "dissolved": false, "counting_down": true, "in_progress": true, "finished": true} {
		t.Run(status, func(t *testing.T) {
			svc := &stubLobbyService{lobbyFn: func(context.Context, uuid.UUID, uuid.UUID) (app.RoomLobby, error) {
				lobby := waitingLobby(roomID)
				lobby.Status = status
				return lobby, nil
			}}
			rr := serveLobby(t, svc, http.MethodGet, "/", map[string]string{"id": roomID.String()}, nil, (*handlers.LobbyHandler).Lobby)
			if got := decodeJSON[handlers.Lobby](t, rr); rr.Code != http.StatusOK || got.Status != status || got.Started != started {
				t.Fatalf("status = %d, lobby = %+v; want started=%v", rr.Code, got, started)
			}
		})
	}
}

func TestLobbyUnavailableRoom(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"not a member", app.ErrParticipantNotFound},
		{"missing", app.ErrRoomNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &stubLobbyService{lobbyFn: func(context.Context, uuid.UUID, uuid.UUID) (app.RoomLobby, error) {
				return app.RoomLobby{}, tc.err
			}}
			rr := serveLobby(t, svc, http.MethodGet, "/", map[string]string{"id": uuid.NewString()}, nil, (*handlers.LobbyHandler).Lobby)
			if e := assertError(t, rr, http.StatusNotFound, ""); e.Message == "" {
				t.Errorf("error has no message: %s", rr.Body.String())
			}
		})
	}
}

func TestLobbyChangePresetAndUnready(t *testing.T) {
	roomID, raceTypeID := uuid.New(), uuid.New()
	var calls []string
	svc := &stubLobbyService{
		changeTypeFn: func(_ context.Context, caller, gotRoom, gotType uuid.UUID) error {
			calls = append(calls, fmt.Sprintf("type:%v:%v:%v", caller == lobbyUser.ID, gotRoom == roomID, gotType == raceTypeID))
			return nil
		},
		unreadyFn: func(_ context.Context, userID, gotRoom uuid.UUID) error {
			calls = append(calls, fmt.Sprintf("unready:%v:%v", userID == lobbyUser.ID, gotRoom == roomID))
			return nil
		},
	}
	ids := map[string]string{"id": roomID.String()}
	preset := map[string]string{"race_type_id": raceTypeID.String()}
	for _, rr := range []*httptest.ResponseRecorder{
		serveLobby(t, svc, http.MethodPut, "/", ids, preset, (*handlers.LobbyHandler).ChangePreset),
		serveLobby(t, svc, http.MethodPost, "/", ids, nil, (*handlers.LobbyHandler).MarkUnready),
	} {
		if rr.Code != http.StatusNoContent {
			t.Errorf("status = %d, want 204", rr.Code)
		}
	}
	if strings.Join(calls, ",") != "type:true:true:true,unready:true:true" {
		t.Errorf("calls = %v", calls)
	}

	svc.changeTypeFn = func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error { return app.ErrNotHost }
	assertError(t, serveLobby(t, svc, http.MethodPut, "/", ids, preset, (*handlers.LobbyHandler).ChangePreset), http.StatusForbidden, "not_host")
	assertError(t, serveLobby(t, svc, http.MethodPut, "/", ids, map[string]string{"race_type_id": "nope"}, (*handlers.LobbyHandler).ChangePreset), http.StatusBadRequest, "invalid_preset")
}

func TestLobbyInviteFriend(t *testing.T) {
	roomID, friend := uuid.New(), uuid.New()
	for _, tc := range []struct {
		err  error
		code int
	}{
		{nil, http.StatusNoContent},
		{app.ErrForbidden, http.StatusForbidden},
		{app.ErrRoomNotJoinable, http.StatusConflict},
		{app.ErrParticipantNotFound, http.StatusNotFound},
	} {
		t.Run(fmt.Sprint(tc.err), func(t *testing.T) {
			svc := &stubLobbyService{inviteFn: func(_ context.Context, inviter, gotRoom, invitee uuid.UUID) error {
				if inviter != lobbyUser.ID || gotRoom != roomID || invitee != friend {
					t.Errorf("InviteFriend(%s, %s, %s)", inviter, gotRoom, invitee)
				}
				return tc.err
			}}
			rr := serveLobby(t, svc, http.MethodPost, "/", map[string]string{"id": roomID.String()}, map[string]string{"user_id": friend.String()}, (*handlers.LobbyHandler).Invite)
			if rr.Code != tc.code {
				t.Fatalf("status = %d, want %d", rr.Code, tc.code)
			}
		})
	}
}

func TestLobbyRaceTypesAndInvites(t *testing.T) {
	inviteID, roomID, presetID := uuid.New(), uuid.New(), uuid.New()
	svc := &stubLobbyService{
		presetsFn: func(context.Context) ([]app.PresetOption, error) {
			return []app.PresetOption{{ID: presetID, Label: "1000m", TargetMillimeters: 1000000}}, nil
		},
		pendingFn: func(_ context.Context, userID uuid.UUID) ([]app.RoomInvite, error) {
			if userID != lobbyUser.ID {
				t.Errorf("PendingInvites(%s)", userID)
			}
			return []app.RoomInvite{{ID: inviteID, RoomID: roomID, RaceLabel: "500m", Inviter: app.PublicPlayer{Name: "Ada"}}}, nil
		},
	}
	types := decodeJSON[handlers.RaceTypes](t, serveLobby(t, svc, http.MethodGet, "/", nil, nil, (*handlers.LobbyHandler).RaceTypes))
	if len(types.RaceTypes) != 1 || types.RaceTypes[0] != (handlers.RaceType{ID: presetID, Label: "1000m", TargetMillimeters: 1000000}) {
		t.Errorf("race types = %+v", types)
	}
	if types.WarmupMinutesMin != app.MinWarmupMinutes || types.WarmupMinutesMax != app.MaxWarmupMinutes {
		t.Errorf("warmup bounds = %d..%d", types.WarmupMinutesMin, types.WarmupMinutesMax)
	}
	invites := decodeJSON[[]handlers.Invite](t, serveLobby(t, svc, http.MethodGet, "/", nil, nil, (*handlers.LobbyHandler).Invites))
	if len(invites) != 1 || invites[0].ID != inviteID || invites[0].RoomID != roomID || invites[0].Inviter.Name != "Ada" || invites[0].RaceLabel != "500m" {
		t.Errorf("invites = %+v", invites)
	}
}

func TestLobbyAcceptAndDeclineInvite(t *testing.T) {
	roomID, inviteID := uuid.New(), uuid.New()
	ids := map[string]string{"id": inviteID.String()}
	svc := &stubLobbyService{
		acceptFn: func(_ context.Context, userID, gotInvite uuid.UUID) (uuid.UUID, error) {
			if userID != lobbyUser.ID || gotInvite != inviteID {
				t.Errorf("AcceptInvite(%s, %s)", userID, gotInvite)
			}
			return roomID, nil
		},
		declineFn: func(_ context.Context, userID, gotInvite uuid.UUID) error {
			if userID != lobbyUser.ID || gotInvite != inviteID {
				t.Errorf("DeclineInvite(%s, %s)", userID, gotInvite)
			}
			return nil
		},
	}
	rr := serveLobby(t, svc, http.MethodPost, "/", ids, nil, (*handlers.LobbyHandler).AcceptInvite)
	if got := decodeJSON[map[string]string](t, rr); rr.Code != http.StatusOK || got["room_id"] != roomID.String() {
		t.Errorf("accept: status = %d, body = %v", rr.Code, got)
	}
	if rr = serveLobby(t, svc, http.MethodPost, "/", ids, nil, (*handlers.LobbyHandler).DeclineInvite); rr.Code != http.StatusNoContent {
		t.Errorf("decline: status = %d", rr.Code)
	}

	// An invite to a room that has started or filled is refused.
	svc.acceptFn = func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
		return uuid.Nil, app.ErrRoomNotJoinable
	}
	assertError(t, serveLobby(t, svc, http.MethodPost, "/", ids, nil, (*handlers.LobbyHandler).AcceptInvite), http.StatusConflict, "room_not_joinable")
	// Declining twice is harmless.
	svc.declineFn = func(context.Context, uuid.UUID, uuid.UUID) error { return app.ErrRoomNotFound }
	if rr = serveLobby(t, svc, http.MethodPost, "/", ids, nil, (*handlers.LobbyHandler).DeclineInvite); rr.Code != http.StatusNoContent {
		t.Errorf("repeat decline status = %d", rr.Code)
	}
	svc.declineFn = func(context.Context, uuid.UUID, uuid.UUID) error { return errors.New("db down") }
	if rr = serveLobby(t, svc, http.MethodPost, "/", ids, nil, (*handlers.LobbyHandler).DeclineInvite); rr.Code != http.StatusInternalServerError || strings.Contains(rr.Body.String(), "db down") {
		t.Errorf("failed decline status = %d body = %s", rr.Code, rr.Body.String())
	}
}
