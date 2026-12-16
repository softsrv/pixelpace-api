package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/auth"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/handlers"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// stubUserService implements the (unexported) userServicer interface that
// SessionHandler depends on.
type stubUserService struct {
	listFn   func(context.Context, uuid.UUID) ([]db.RefreshToken, error)
	revokeFn func(context.Context, uuid.UUID, uuid.UUID) (db.RefreshToken, error)
}

func (s *stubUserService) ListSessions(ctx context.Context, id uuid.UUID) ([]db.RefreshToken, error) {
	if s.listFn != nil {
		return s.listFn(ctx, id)
	}
	return nil, nil
}

func (s *stubUserService) RevokeSession(ctx context.Context, userID, tokenID uuid.UUID) (db.RefreshToken, error) {
	if s.revokeFn != nil {
		return s.revokeFn(ctx, userID, tokenID)
	}
	return db.RefreshToken{}, nil
}

// authedRequest wraps h in the real Authenticate middleware and returns a
// request carrying a valid access-token cookie for userID, so the handler sees
// the user in context exactly as it would in production.
func authedRequest(t *testing.T, h http.HandlerFunc, userID uuid.UUID, method, target string) (http.Handler, *http.Request) {
	t.Helper()
	fetcher := &handlerUserFetcher{user: db.User{ID: userID, Email: "a@b.com", EmailVerified: true}}
	protected := middleware.Authenticate(fetcher, testJWTSecret)(h)

	tp, err := auth.IssueAccessToken(userID, "a@b.com", testJWTSecret, 15*time.Minute)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	req := httptest.NewRequest(method, target, nil)
	req.AddCookie(&http.Cookie{Name: "access_token", Value: tp.AccessToken})
	return protected, req
}

func TestListSessions_Success(t *testing.T) {
	t.Parallel()
	userID := uuid.New()
	stub := &stubUserService{
		listFn: func(context.Context, uuid.UUID) ([]db.RefreshToken, error) {
			return []db.RefreshToken{
				{ID: uuid.New(), TokenHash: auth.HashToken("rt-current"), DeviceName: pgtype.Text{String: "Firefox on Linux", Valid: true}},
				{ID: uuid.New(), TokenHash: auth.HashToken("rt-other")},
			}, nil
		},
	}
	h := handlers.NewSessionHandler(stub, false)

	protected, req := authedRequest(t, h.ListSessions, userID, http.MethodGet, "/auth/sessions")
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "rt-current"})
	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	sessions := decodeJSON[[]handlers.Session](t, rr)
	if len(sessions) != 2 {
		t.Fatalf("sessions = %+v, want 2", sessions)
	}
	if !sessions[0].Current || sessions[1].Current {
		t.Errorf("current = %v, %v; want only the request's own session marked", sessions[0].Current, sessions[1].Current)
	}
	if sessions[0].DeviceName == nil || *sessions[0].DeviceName != "Firefox on Linux" || sessions[1].DeviceName != nil {
		t.Errorf("device names = %v, %v; want the named device and null", sessions[0].DeviceName, sessions[1].DeviceName)
	}
}

func TestRevokeSession_InvalidIDReturns400(t *testing.T) {
	t.Parallel()
	userID := uuid.New()
	h := handlers.NewSessionHandler(&stubUserService{}, false)

	protected, req := authedRequest(t, h.RevokeSession, userID, http.MethodDelete, "/auth/sessions/not-a-uuid")
	req.SetPathValue("id", "not-a-uuid")
	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rr.Code)
	}
}

func TestRevokeSession_ForbiddenReturns404(t *testing.T) {
	t.Parallel()
	userID := uuid.New()
	tokenID := uuid.New()
	stub := &stubUserService{
		revokeFn: func(context.Context, uuid.UUID, uuid.UUID) (db.RefreshToken, error) {
			return db.RefreshToken{}, app.ErrForbidden
		},
	}
	h := handlers.NewSessionHandler(stub, false)

	protected, req := authedRequest(t, h.RevokeSession, userID, http.MethodDelete, "/auth/sessions/"+tokenID.String())
	req.SetPathValue("id", tokenID.String())
	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	// Ownership failures are masked as 404 so they don't confirm a token exists.
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
}

func TestRevokeSession_Outcomes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		presented string
		signedOut bool
	}{
		{"another session", "rt-current", false},
		{"no cookie", "", false},
		{"own session", "rt-revoked", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			userID, tokenID := uuid.New(), uuid.New()
			stub := &stubUserService{
				revokeFn: func(_ context.Context, gotUser, gotToken uuid.UUID) (db.RefreshToken, error) {
					if gotUser != userID || gotToken != tokenID {
						t.Errorf("revoke %s/%s, want %s/%s", gotUser, gotToken, userID, tokenID)
					}
					return db.RefreshToken{ID: tokenID, TokenHash: auth.HashToken("rt-revoked")}, nil
				},
			}
			h := handlers.NewSessionHandler(stub, false)

			protected, req := authedRequest(t, h.RevokeSession, userID, http.MethodDelete, "/auth/sessions/"+tokenID.String())
			req.SetPathValue("id", tokenID.String())
			if tc.presented != "" {
				req.AddCookie(&http.Cookie{Name: "refresh_token", Value: tc.presented})
			}
			rr := httptest.NewRecorder()
			protected.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			if got := decodeJSON[map[string]bool](t, rr)["signed_out"]; got != tc.signedOut {
				t.Errorf("signed_out = %v, want %v", got, tc.signedOut)
			}
			cleared := false
			for _, c := range rr.Result().Cookies() {
				if c.Name == "refresh_token" && c.MaxAge < 0 {
					cleared = true
				}
			}
			if cleared != tc.signedOut {
				t.Errorf("refresh cookie cleared = %v, want %v", cleared, tc.signedOut)
			}
		})
	}
}
