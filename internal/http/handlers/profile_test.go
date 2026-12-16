package handlers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/handlers"
	"github.com/softsrv/pixelpace-api/internal/users"
)

type stubProfileUserService struct {
	deleteAccountFn  func(ctx context.Context, userID uuid.UUID) error
	setDisplayNameFn func(ctx context.Context, userID uuid.UUID, name string) error
}

func (s *stubProfileUserService) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	if s.deleteAccountFn != nil {
		return s.deleteAccountFn(ctx, userID)
	}
	return nil
}

func (s *stubProfileUserService) SetDisplayName(ctx context.Context, userID uuid.UUID, name string) error {
	if s.setDisplayNameFn != nil {
		return s.setDisplayNameFn(ctx, userID, name)
	}
	return nil
}

type stubProfileAuthService struct {
	changePasswordFn func(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error
}

func (s *stubProfileAuthService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	if s.changePasswordFn != nil {
		return s.changePasswordFn(ctx, userID, currentPassword, newPassword)
	}
	return nil
}

func TestProfileSetDisplayName_Success(t *testing.T) {
	actorID := uuid.New()
	var gotUserID uuid.UUID
	var gotName string
	called := false

	userSvc := &stubProfileUserService{
		setDisplayNameFn: func(ctx context.Context, userID uuid.UUID, name string) error {
			called = true
			gotUserID = userID
			gotName = name
			return nil
		},
	}

	h := handlers.NewProfileHandler(&stubProfileAuthService{}, userSvc, false)
	protected, req := authedRequest(t, h.SetDisplayName, actorID, http.MethodPut, "/me/display-name")

	setJSONBody(t, req, map[string]string{"display_name": "  RowerOne  "})

	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	if !called {
		t.Fatal("SetDisplayName was not called")
	}
	if gotUserID != actorID {
		t.Fatalf("got userID %v, want %v", gotUserID, actorID)
	}
	if gotName != "RowerOne" {
		t.Fatalf("got name %q, want %q", gotName, "RowerOne")
	}
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	if me := decodeJSON[handlers.MeResponse](t, rr); me.ID != actorID || me.DisplayName == nil || *me.DisplayName != "RowerOne" {
		t.Fatalf("body = %s, want the account with the new name", rr.Body.String())
	}
}

func TestProfileSetDisplayName_IgnoresPostedUserID(t *testing.T) {
	actorID := uuid.New()
	spoofID := uuid.New()
	var gotUserID uuid.UUID

	userSvc := &stubProfileUserService{
		setDisplayNameFn: func(ctx context.Context, userID uuid.UUID, name string) error {
			gotUserID = userID
			return nil
		},
	}

	h := handlers.NewProfileHandler(&stubProfileAuthService{}, userSvc, false)
	protected, req := authedRequest(t, h.SetDisplayName, actorID, http.MethodPut, "/me/display-name")

	setJSONBody(t, req, map[string]string{"display_name": "RowerOne", "user_id": spoofID.String()})

	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	if gotUserID != actorID {
		t.Fatalf("got userID %v, want context user %v (spoofed was %v)", gotUserID, actorID, spoofID)
	}
}

func TestProfileSetDisplayName_ErrDisplayNameTaken(t *testing.T) {
	actorID := uuid.New()
	userSvc := &stubProfileUserService{
		setDisplayNameFn: func(ctx context.Context, userID uuid.UUID, name string) error {
			return app.ErrDisplayNameTaken
		},
	}

	h := handlers.NewProfileHandler(&stubProfileAuthService{}, userSvc, false)
	protected, req := authedRequest(t, h.SetDisplayName, actorID, http.MethodPut, "/me/display-name")

	setJSONBody(t, req, map[string]string{"display_name": "RowerOne"})

	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
	if e := decodeJSON[apiError](t, rr); e.Error != "display_name_taken" || !strings.Contains(e.Message, "name is already taken") {
		t.Fatalf("body %q does not contain 'name is already taken'", rr.Body.String())
	}
}

func TestProfileSetDisplayName_ValidationError(t *testing.T) {
	validationErrors := []error{
		users.ErrDisplayNameEmpty,
		users.ErrDisplayNameTooShort,
		users.ErrDisplayNameTooLong,
		users.ErrDisplayNameLooksLikeEmail,
		users.ErrDisplayNameInvalidChars,
	}

	for _, vErr := range validationErrors {
		t.Run(vErr.Error(), func(t *testing.T) {
			actorID := uuid.New()
			userSvc := &stubProfileUserService{
				setDisplayNameFn: func(ctx context.Context, userID uuid.UUID, name string) error {
					return vErr
				},
			}

			h := handlers.NewProfileHandler(&stubProfileAuthService{}, userSvc, false)
			protected, req := authedRequest(t, h.SetDisplayName, actorID, http.MethodPut, "/me/display-name")
			setJSONBody(t, req, map[string]string{"display_name": "invalid"})

			rr := httptest.NewRecorder()
			protected.ServeHTTP(rr, req)

			if e := assertError(t, rr, http.StatusUnprocessableEntity, "display_name_invalid"); e.Message != vErr.Error() {
				t.Fatalf("message = %q, want %q", e.Message, vErr.Error())
			}
		})
	}
}

func TestProfileSetDisplayName_UnexpectedError(t *testing.T) {
	actorID := uuid.New()
	userSvc := &stubProfileUserService{
		setDisplayNameFn: func(ctx context.Context, userID uuid.UUID, name string) error {
			return errors.New("db outage")
		},
	}

	h := handlers.NewProfileHandler(&stubProfileAuthService{}, userSvc, false)
	protected, req := authedRequest(t, h.SetDisplayName, actorID, http.MethodPut, "/me/display-name")
	setJSONBody(t, req, map[string]string{"display_name": "RowerOne"})

	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	e := assertError(t, rr, http.StatusInternalServerError, "internal")
	if !strings.Contains(e.Message, "Failed to update display name") || strings.Contains(rr.Body.String(), "db outage") {
		t.Fatalf("body %q", rr.Body.String())
	}
}

func TestProfileMe_ReportsConcept2Availability(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		h := handlers.NewProfileHandler(&stubProfileAuthService{}, &stubProfileUserService{}, false)
		h.SetConcept2Enabled(enabled)
		user := db.User{ID: uuid.New(), Email: "rower@example.com", EmailVerified: true}
		rr := serveAuthenticated(t, user, http.HandlerFunc(h.Me), httptest.NewRequest(http.MethodGet, "/me", nil))
		me := decodeJSON[handlers.MeResponse](t, rr)
		if rr.Code != http.StatusOK || me.ID != user.ID || me.Email != user.Email || !me.EmailVerified || me.Concept2Enabled != enabled {
			t.Errorf("enabled=%v: status %d, me = %+v", enabled, rr.Code, me)
		}
		if me.DisplayName != nil {
			t.Errorf("display name = %q, want null", *me.DisplayName)
		}
	}
}

func TestProfileChangePassword(t *testing.T) {
	actorID := uuid.New()
	for _, tc := range []struct {
		name    string
		confirm string
		err     error
		status  int
		code    string
	}{
		{"changed", "new-password-1", nil, http.StatusNoContent, ""},
		{"mismatch", "other", nil, http.StatusUnprocessableEntity, "password_mismatch"},
		{"wrong current", "new-password-1", app.ErrInvalidCredentials, http.StatusUnprocessableEntity, "invalid_current_password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			authSvc := &stubProfileAuthService{changePasswordFn: func(_ context.Context, userID uuid.UUID, current, next string) error {
				if userID != actorID || current != "old-password" || next != "new-password-1" {
					t.Errorf("ChangePassword(%s, %q, %q)", userID, current, next)
				}
				return tc.err
			}}
			h := handlers.NewProfileHandler(authSvc, &stubProfileUserService{}, false)
			protected, req := authedRequest(t, h.ChangePassword, actorID, http.MethodPost, "/me/password")
			setJSONBody(t, req, map[string]string{"current_password": "old-password", "new_password": "new-password-1", "confirm_password": tc.confirm})
			rr := httptest.NewRecorder()
			protected.ServeHTTP(rr, req)
			if tc.code == "" {
				if rr.Code != tc.status {
					t.Fatalf("status = %d, want %d", rr.Code, tc.status)
				}
				return
			}
			assertError(t, rr, tc.status, tc.code)
		})
	}
}

func TestProfileDeleteAccount_ClearsCookies(t *testing.T) {
	actorID := uuid.New()
	var deleted uuid.UUID
	h := handlers.NewProfileHandler(&stubProfileAuthService{}, &stubProfileUserService{
		deleteAccountFn: func(_ context.Context, userID uuid.UUID) error { deleted = userID; return nil },
	}, false)
	protected, req := authedRequest(t, h.DeleteAccount, actorID, http.MethodDelete, "/me")
	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent || deleted != actorID {
		t.Fatalf("status = %d, deleted %s; want 204 deleting %s", rr.Code, deleted, actorID)
	}
	if c := cookieByName(rr.Result().Cookies(), "access_token"); c == nil || c.MaxAge >= 0 {
		t.Error("access_token cookie not cleared")
	}
}

// setJSONBody replaces req's body with body encoded as JSON.
func setJSONBody(t *testing.T, req *http.Request, body any) {
	t.Helper()
	src := jsonRequest(t, req.Method, req.URL.String(), body)
	req.Body, req.ContentLength = src.Body, src.ContentLength
	req.Header.Set("Content-Type", "application/json")
}
