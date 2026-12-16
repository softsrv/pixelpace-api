package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/handlers"
)

type stubRoomRaceViewer struct {
	roomRaceFn func(ctx context.Context, roomID, userID uuid.UUID) (app.RoomRace, error)
	readyFn    func(ctx context.Context, roomID, userID uuid.UUID) error
	resultsFn  func(ctx context.Context, roomID, userID uuid.UUID) (app.RaceResults, error)
}

func (s *stubRoomRaceViewer) RoomRace(ctx context.Context, roomID, userID uuid.UUID) (app.RoomRace, error) {
	return s.roomRaceFn(ctx, roomID, userID)
}

func (s *stubRoomRaceViewer) MarkEquipmentReady(ctx context.Context, roomID, userID uuid.UUID) error {
	return s.readyFn(ctx, roomID, userID)
}

func (s *stubRoomRaceViewer) Results(ctx context.Context, roomID, userID uuid.UUID) (app.RaceResults, error) {
	return s.resultsFn(ctx, roomID, userID)
}

type raceEndpoint int

const (
	racePageEndpoint raceEndpoint = iota
	raceStatusEndpoint
	raceReadyEndpoint
	raceResultsEndpoint
)

func (e raceEndpoint) String() string {
	return [...]string{"page", "status", "ready", "results"}[e]
}

func serveRacePage(t *testing.T, viewer *stubRoomRaceViewer, user db.User, pathID string, endpoint raceEndpoint) *httptest.ResponseRecorder {
	t.Helper()
	h := handlers.NewRacePageHandler(viewer)
	method, path, fn := http.MethodGet, "/rooms/"+pathID+"/race", h.Race
	switch endpoint {
	case raceStatusEndpoint:
		path, fn = path+"/status", h.Status
	case raceReadyEndpoint:
		method, path, fn = http.MethodPost, path+"/ready", h.Ready
	case raceResultsEndpoint:
		path, fn = path+"/results", h.Results
	}
	req := httptest.NewRequest(method, path, nil)
	req.SetPathValue("id", pathID)
	return serveAuthenticated(t, user, http.HandlerFunc(fn), req)
}

func racer(id uuid.UUID, name string, ready bool) app.RaceRacer {
	return app.RaceRacer{PublicPlayer: app.PublicPlayer{UserID: id, Name: name}, EquipmentReady: ready}
}

func TestRacePageStatusReportsReadinessStartAndRace(t *testing.T) {
	user := db.User{ID: uuid.New(), Email: "self@example.com", EmailVerified: true}
	roomID, raceID, rival := uuid.New(), uuid.New(), uuid.New()
	startsAt := time.Date(2026, 10, 26, 12, 0, 10, 0, time.UTC)
	racers := []app.RaceRacer{racer(user.ID, "Me", true), racer(rival, "Ada", false)}
	for _, tc := range []struct {
		name     string
		startsAt *time.Time
		raceID   *uuid.UUID
		finished bool
		want     string
	}{
		{"connecting", nil, nil, false, `{"race_starts_at":null,"race_id":null,"finished":false}`},
		{"counting down", &startsAt, nil, false, `{"race_starts_at":"2026-10-26T12:00:10Z","race_id":null,"finished":false}`},
		{"racing", &startsAt, &raceID, false, `{"race_starts_at":"2026-10-26T12:00:10Z","race_id":"` + raceID.String() + `","finished":false}`},
		{"finished", &startsAt, &raceID, true, `{"race_starts_at":"2026-10-26T12:00:10Z","race_id":"` + raceID.String() + `","finished":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			viewer := &stubRoomRaceViewer{roomRaceFn: func(context.Context, uuid.UUID, uuid.UUID) (app.RoomRace, error) {
				return app.RoomRace{RoomID: roomID, RaceID: tc.raceID, RaceStartsAt: tc.startsAt, Racers: racers, Finished: tc.finished}, nil
			}}

			rr := serveRacePage(t, viewer, user, roomID.String(), raceStatusEndpoint)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			if got := rr.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			var got map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode body %q: %v", rr.Body.String(), err)
			}
			var want map[string]any
			_ = json.Unmarshal([]byte(tc.want), &want)
			for k, v := range want {
				if _, present := got[k]; !present {
					t.Errorf("%s missing from status body %s", k, rr.Body.String())
				}
				if fmt.Sprint(got[k]) != fmt.Sprint(v) {
					t.Errorf("%s = %v, want %v", k, got[k], v)
				}
			}
			if _, err := time.Parse(time.RFC3339Nano, fmt.Sprint(got["server_time"])); err != nil {
				t.Errorf("server_time = %v, want an RFC 3339 time", got["server_time"])
			}
			wantRacers := `[{"user_id":"` + user.ID.String() + `","name":"Me","equipment_ready":true},` +
				`{"user_id":"` + rival.String() + `","name":"Ada","equipment_ready":false}]`
			gotRacers, _ := json.Marshal(got["racers"])
			var a, b any
			_ = json.Unmarshal(gotRacers, &a)
			_ = json.Unmarshal([]byte(wantRacers), &b)
			if fmt.Sprint(a) != fmt.Sprint(b) {
				t.Errorf("racers = %s, want %s", gotRacers, wantRacers)
			}
			if strings.Contains(rr.Body.String(), "@") {
				t.Errorf("status leaked an email: %s", rr.Body.String())
			}
		})
	}
}

func TestRacePageReadyMarksCallersEquipment(t *testing.T) {
	user := db.User{ID: uuid.New(), Email: "self@example.com", EmailVerified: true}
	roomID := uuid.New()
	var calls []uuid.UUID
	viewer := &stubRoomRaceViewer{readyFn: func(_ context.Context, gotRoom, gotUser uuid.UUID) error {
		calls = append(calls, gotRoom, gotUser)
		return nil
	}}

	rr := serveRacePage(t, viewer, user, roomID.String(), raceReadyEndpoint)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rr.Code)
	}
	if len(calls) != 2 || calls[0] != roomID || calls[1] != user.ID {
		t.Fatalf("MarkEquipmentReady calls = %v, want (%s, %s)", calls, roomID, user.ID)
	}
}

func TestRacePageServiceErrors(t *testing.T) {
	user := db.User{ID: uuid.New(), Email: "self@example.com", EmailVerified: true}
	roomID := uuid.New()
	for _, tc := range []struct {
		err    error
		status int
	}{
		{app.ErrRoomNotFound, http.StatusNotFound},
		{app.ErrParticipantNotFound, http.StatusNotFound},
		{app.ErrRaceNotStarted, http.StatusConflict},
		{app.ErrInvalidPreset, http.StatusConflict},
		{app.ErrSessionNotConnected, http.StatusGone},
		{errors.New("private database failure"), http.StatusInternalServerError},
	} {
		for _, endpoint := range []raceEndpoint{racePageEndpoint, raceStatusEndpoint, raceReadyEndpoint, raceResultsEndpoint} {
			t.Run(fmt.Sprintf("%v/%s", tc.err, endpoint), func(t *testing.T) {
				fail := fmt.Errorf("wrapped: %w", tc.err)
				viewer := &stubRoomRaceViewer{
					roomRaceFn: func(context.Context, uuid.UUID, uuid.UUID) (app.RoomRace, error) { return app.RoomRace{}, fail },
					readyFn:    func(context.Context, uuid.UUID, uuid.UUID) error { return fail },
					resultsFn:  func(context.Context, uuid.UUID, uuid.UUID) (app.RaceResults, error) { return app.RaceResults{}, fail },
				}

				rr := serveRacePage(t, viewer, user, roomID.String(), endpoint)

				if rr.Code != tc.status {
					t.Errorf("status = %d, want %d", rr.Code, tc.status)
				}
				if got := rr.Header().Get("Content-Type"); got != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", got)
				}
				if strings.Contains(rr.Body.String(), "private database failure") || strings.Contains(rr.Body.String(), "wrapped") {
					t.Errorf("response leaked internal details: %q", rr.Body.String())
				}
			})
		}
	}
}

func TestRacePageRejectsInvalidRoomID(t *testing.T) {
	user := db.User{ID: uuid.New(), Email: "self@example.com", EmailVerified: true}
	viewer := &stubRoomRaceViewer{
		roomRaceFn: func(context.Context, uuid.UUID, uuid.UUID) (app.RoomRace, error) {
			t.Fatal("unexpected service call")
			return app.RoomRace{}, nil
		},
		readyFn: func(context.Context, uuid.UUID, uuid.UUID) error {
			t.Fatal("unexpected service call")
			return nil
		},
		resultsFn: func(context.Context, uuid.UUID, uuid.UUID) (app.RaceResults, error) {
			t.Fatal("unexpected service call")
			return app.RaceResults{}, nil
		},
	}
	for _, endpoint := range []raceEndpoint{racePageEndpoint, raceStatusEndpoint, raceReadyEndpoint, raceResultsEndpoint} {
		rr := serveRacePage(t, viewer, user, "not-a-uuid", endpoint)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s: code = %d, want 400", endpoint, rr.Code)
		}
	}
}

func TestRacePageResultsReturnsResultsJSON(t *testing.T) {
	user := db.User{ID: uuid.New(), Email: "self@example.com", EmailVerified: true}
	roomID, raceID, rival := uuid.New(), uuid.New(), uuid.New()
	rank, elapsed, pace := 1, int64(400000), int64(100000)
	viewer := &stubRoomRaceViewer{resultsFn: func(_ context.Context, gotRoom, gotUser uuid.UUID) (app.RaceResults, error) {
		if gotRoom != roomID || gotUser != user.ID {
			t.Errorf("Results(%s, %s), want (%s, %s)", gotRoom, gotUser, roomID, user.ID)
		}
		return app.RaceResults{RaceID: raceID, Finished: true, TargetMillimeters: 2000000, ActivityType: "race", Results: []app.RaceResult{
			{PublicPlayer: app.PublicPlayer{UserID: user.ID, Name: "Me"}, Rank: &rank, Status: "finished",
				ElapsedMilliseconds: &elapsed, DistanceMillimeters: 2000000, PaceMillisecondsPer500m: &pace},
			{PublicPlayer: app.PublicPlayer{UserID: rival, Name: "Ada"}, Status: "dnf", DistanceMillimeters: 750000},
		}}, nil
	}}

	rr := serveRacePage(t, viewer, user, roomID.String(), raceResultsEndpoint)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := rr.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	want := `{"race_id":"` + raceID.String() + `","finished":true,"target_millimeters":2000000,"activityType":"race","results":[` +
		`{"user_id":"` + user.ID.String() + `","name":"Me","rank":1,"status":"finished","elapsed_milliseconds":400000,"distance_millimeters":2000000,"pace_milliseconds_per_500m":100000},` +
		`{"user_id":"` + rival.String() + `","name":"Ada","rank":null,"status":"dnf","elapsed_milliseconds":null,"distance_millimeters":750000,"pace_milliseconds_per_500m":null}]}`
	var got, wantJSON any
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body %q: %v", rr.Body.String(), err)
	}
	_ = json.Unmarshal([]byte(want), &wantJSON)
	if fmt.Sprint(got) != fmt.Sprint(wantJSON) {
		t.Errorf("body = %s, want %s", rr.Body.String(), want)
	}
	if strings.Contains(rr.Body.String(), `"mode"`) {
		t.Errorf("results JSON unexpectedly contains mode key: %s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "@") {
		t.Errorf("results leaked an email: %s", rr.Body.String())
	}
}

// The race view carries the lineup in participant order by public name, names
// the caller, and carries the piece and the pacer.
func TestRacePageRaceViewJSON(t *testing.T) {
	user := db.User{ID: uuid.New(), Email: "self@example.com", EmailVerified: true}
	roomID, raceID, first, last := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	viewer := &stubRoomRaceViewer{roomRaceFn: func(_ context.Context, gotRoom, gotUser uuid.UUID) (app.RoomRace, error) {
		if gotRoom != roomID || gotUser != user.ID {
			t.Errorf("RoomRace(%s, %s), want (%s, %s)", gotRoom, gotUser, roomID, user.ID)
		}
		return app.RoomRace{RoomID: roomID, RaceID: &raceID, Label: "2000m", TargetMillimeters: 2000000, ActivityType: "time_trial",
			Racers: []app.RaceRacer{racer(first, "Ada", true), racer(user.ID, "Me", false), racer(last, "Grace", false)},
			Pacer:  &app.RacePacer{ElapsedMilliseconds: 110000}, Finished: true}, nil
	}}

	rr := serveRacePage(t, viewer, user, roomID.String(), racePageEndpoint)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rr.Code, rr.Body.String())
	}
	view := decodeJSON[handlers.RaceView](t, rr)
	if view.RoomID != roomID || view.SelfID != user.ID || view.RaceID == nil || *view.RaceID != raceID {
		t.Errorf("view ids = %+v", view)
	}
	if view.Label != "2000m" || view.TargetMillimeters != 2000000 || view.ActivityType != "time_trial" || !view.Finished {
		t.Errorf("view piece = %+v", view)
	}
	var names []string
	for _, r := range view.Racers {
		names = append(names, r.Name)
	}
	if fmt.Sprint(names) != "[Ada Me Grace]" {
		t.Errorf("racers = %v, want [Ada Me Grace]", names)
	}
	if view.Pacer == nil || view.Pacer.ElapsedMilliseconds != 110000 {
		t.Errorf("pacer = %+v, want 110000ms", view.Pacer)
	}
	if strings.Contains(rr.Body.String(), "@") {
		t.Errorf("race view leaked an email: %s", rr.Body.String())
	}
}

// A room still in its lobby, a racer dropped before the start and a solo
// session whose rowing machine never connected each get a distinct answer
// the web app acts on.
func TestRacePageRaceViewErrors(t *testing.T) {
	user := db.User{ID: uuid.New(), Email: "self@example.com", EmailVerified: true}
	for _, tc := range []struct {
		err     error
		status  int
		code    string
		message string
	}{
		{app.ErrRaceNotStarted, http.StatusConflict, "race_not_started", ""},
		{app.ErrParticipantNotFound, http.StatusNotFound, "not_in_race", "removed from it before the start"},
		{app.ErrSessionNotConnected, http.StatusGone, "session_not_connected", "wasn't connected, so the session didn't start"},
	} {
		viewer := &stubRoomRaceViewer{roomRaceFn: func(context.Context, uuid.UUID, uuid.UUID) (app.RoomRace, error) {
			return app.RoomRace{}, fmt.Errorf("room race: %w", tc.err)
		}}
		rr := serveRacePage(t, viewer, user, uuid.NewString(), racePageEndpoint)
		e := assertError(t, rr, tc.status, tc.code)
		if !strings.Contains(e.Message, tc.message) {
			t.Errorf("%v: message = %q, want it to contain %q", tc.err, e.Message, tc.message)
		}
	}
}
