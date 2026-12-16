package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/auth"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/handlers"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// stubAuthService implements the (unexported) authServicer interface that
// AuthHandler depends on. Each behavior is a function field so individual tests
// can inject exactly the outcome they need.
type stubAuthService struct {
	registerFn   func(context.Context, string, string) (db.User, error)
	loginFn      func(context.Context, string, string, app.DeviceMeta) (app.TokenResult, error)
	logoutFn     func(context.Context, string) error
	refreshFn    func(context.Context, string, app.DeviceMeta) (app.TokenResult, error)
	reqResetFn   func(context.Context, string) error
	complResetFn func(context.Context, string, string) error
	verifyFn     func(context.Context, string, app.DeviceMeta) (app.TokenResult, error)
	resendFn     func(context.Context, uuid.UUID) error
}

func (s *stubAuthService) Register(ctx context.Context, email, password string) (db.User, error) {
	if s.registerFn != nil {
		return s.registerFn(ctx, email, password)
	}
	return db.User{}, nil
}

func (s *stubAuthService) Login(ctx context.Context, email, password string, m app.DeviceMeta) (app.TokenResult, error) {
	if s.loginFn != nil {
		return s.loginFn(ctx, email, password, m)
	}
	return app.TokenResult{}, nil
}

func (s *stubAuthService) Logout(ctx context.Context, raw string) error {
	if s.logoutFn != nil {
		return s.logoutFn(ctx, raw)
	}
	return nil
}

func (s *stubAuthService) Refresh(ctx context.Context, raw string, m app.DeviceMeta) (app.TokenResult, error) {
	if s.refreshFn != nil {
		return s.refreshFn(ctx, raw, m)
	}
	return app.TokenResult{}, nil
}

func (s *stubAuthService) RequestPasswordReset(ctx context.Context, email string) error {
	if s.reqResetFn != nil {
		return s.reqResetFn(ctx, email)
	}
	return nil
}

func (s *stubAuthService) CompletePasswordReset(ctx context.Context, token, pw string) error {
	if s.complResetFn != nil {
		return s.complResetFn(ctx, token, pw)
	}
	return nil
}

func (s *stubAuthService) VerifyEmail(ctx context.Context, token string, m app.DeviceMeta) (app.TokenResult, error) {
	if s.verifyFn != nil {
		return s.verifyFn(ctx, token, m)
	}
	return app.TokenResult{}, nil
}

func (s *stubAuthService) ResendVerification(ctx context.Context, id uuid.UUID) error {
	if s.resendFn != nil {
		return s.resendFn(ctx, id)
	}
	return nil
}

func okTokens(verified bool) app.TokenResult {
	return app.TokenResult{
		AccessToken:        "access-token-value",
		AccessTokenExpiry:  time.Now().Add(15 * time.Minute),
		RefreshToken:       "refresh-token-value",
		RefreshTokenExpiry: time.Now().Add(720 * time.Hour),
		EmailVerified:      verified,
	}
}

func cookieByName(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

type sessionBody struct {
	AccessToken   string `json:"access_token"`
	EmailVerified bool   `json:"email_verified"`
}

func credentials(email, password string) map[string]string {
	return map[string]string{"email": email, "password": password}
}

func TestLogin_SuccessVerified(t *testing.T) {
	t.Parallel()
	stub := &stubAuthService{
		loginFn: func(context.Context, string, string, app.DeviceMeta) (app.TokenResult, error) {
			return okTokens(true), nil
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	rr := httptest.NewRecorder()
	h.Login(rr, jsonRequest(t, http.MethodPost, "/auth/login", credentials("a@b.com", "password123")))

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := decodeJSON[sessionBody](t, rr)
	if body.AccessToken != "access-token-value" || !body.EmailVerified {
		t.Errorf("body = %+v", body)
	}
	cookies := rr.Result().Cookies()
	if cookieByName(cookies, "access_token") == nil {
		t.Error("access_token cookie not set")
	}
	if cookieByName(cookies, "refresh_token") == nil {
		t.Error("refresh_token cookie not set")
	}
}

func TestLogin_SuccessUnverifiedReportsIt(t *testing.T) {
	t.Parallel()
	stub := &stubAuthService{
		loginFn: func(context.Context, string, string, app.DeviceMeta) (app.TokenResult, error) {
			return okTokens(false), nil
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	rr := httptest.NewRecorder()
	h.Login(rr, jsonRequest(t, http.MethodPost, "/auth/login", credentials("a@b.com", "password123")))

	if body := decodeJSON[sessionBody](t, rr); rr.Code != http.StatusOK || body.EmailVerified {
		t.Errorf("status = %d, body = %+v; want 200 with email_verified false", rr.Code, body)
	}
}

func TestLogin_InvalidCredentialsReturns401(t *testing.T) {
	t.Parallel()
	stub := &stubAuthService{
		loginFn: func(context.Context, string, string, app.DeviceMeta) (app.TokenResult, error) {
			return app.TokenResult{}, app.ErrInvalidCredentials
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	rr := httptest.NewRecorder()
	h.Login(rr, jsonRequest(t, http.MethodPost, "/auth/login", credentials("a@b.com", "wrong")))

	assertError(t, rr, http.StatusUnauthorized, "invalid_credentials")
	if cookieByName(rr.Result().Cookies(), "access_token") != nil {
		t.Error("failed login set a cookie")
	}
}

func TestLogin_AccountLockedReturns423(t *testing.T) {
	t.Parallel()
	stub := &stubAuthService{
		loginFn: func(context.Context, string, string, app.DeviceMeta) (app.TokenResult, error) {
			return app.TokenResult{}, app.ErrAccountLocked
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	rr := httptest.NewRecorder()
	h.Login(rr, jsonRequest(t, http.MethodPost, "/auth/login", credentials("a@b.com", "x")))

	assertError(t, rr, http.StatusLocked, "account_locked")
}

// A form post (what a cross-site page can send without a preflight) is
// refused: the API takes JSON only.
func TestLogin_RefusesFormBodies(t *testing.T) {
	t.Parallel()
	called := false
	stub := &stubAuthService{
		loginFn: func(context.Context, string, string, app.DeviceMeta) (app.TokenResult, error) {
			called = true
			return okTokens(true), nil
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(url.Values{"email": {"a@b.com"}, "password": {"x"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.Login(rr, req)

	if rr.Code != http.StatusUnsupportedMediaType || called {
		t.Errorf("status = %d, service called = %v; want 415 and no call", rr.Code, called)
	}
}

func TestRegister_SuccessSetsCookies(t *testing.T) {
	t.Parallel()
	stub := &stubAuthService{
		registerFn: func(context.Context, string, string) (db.User, error) {
			return db.User{ID: uuid.New(), Email: "a@b.com"}, nil
		},
		loginFn: func(context.Context, string, string, app.DeviceMeta) (app.TokenResult, error) {
			return okTokens(false), nil
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	rr := httptest.NewRecorder()
	h.Register(rr, jsonRequest(t, http.MethodPost, "/auth/register", credentials("a@b.com", "password123")))

	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rr.Code)
	}
	if cookieByName(rr.Result().Cookies(), "access_token") == nil {
		t.Error("access_token cookie not set after register")
	}
}

func TestLogout_ClearsCookiesAndRevokes(t *testing.T) {
	t.Parallel()
	var revoked string
	stub := &stubAuthService{
		logoutFn: func(_ context.Context, raw string) error { revoked = raw; return nil },
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "rt-123"})
	rr := httptest.NewRecorder()
	h.Logout(rr, req)

	if revoked != "rt-123" {
		t.Errorf("Logout called with %q, want rt-123", revoked)
	}
	if rr.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rr.Code)
	}
	if c := cookieByName(rr.Result().Cookies(), "access_token"); c == nil || c.MaxAge >= 0 {
		t.Error("access_token cookie not expired on logout")
	}
}

func TestRefresh_MissingCookieReturns401(t *testing.T) {
	t.Parallel()
	h := handlers.NewAuthHandler(&stubAuthService{}, false, 0)

	rr := httptest.NewRecorder()
	h.Refresh(rr, httptest.NewRequest(http.MethodPost, "/auth/refresh", nil))

	assertError(t, rr, http.StatusUnauthorized, "")
}

func TestRefresh_SuccessSetsCookies(t *testing.T) {
	t.Parallel()
	stub := &stubAuthService{
		refreshFn: func(context.Context, string, app.DeviceMeta) (app.TokenResult, error) {
			return okTokens(true), nil
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "rt-123"})
	rr := httptest.NewRecorder()
	h.Refresh(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rr.Code)
	}
	if cookieByName(rr.Result().Cookies(), "access_token") == nil {
		t.Error("access_token cookie not refreshed")
	}
}

func TestVerifyEmail_Outcomes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		token  string
		err    error
		status int
		code   string
	}{
		{"verified", "tok", nil, http.StatusOK, ""},
		{"expired", "tok", app.ErrTokenExpired, http.StatusGone, "token_expired"},
		{"invalid", "tok", app.ErrTokenInvalid, http.StatusBadRequest, "invalid_token"},
		{"missing token", "", nil, http.StatusBadRequest, "invalid_token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubAuthService{verifyFn: func(_ context.Context, token string, _ app.DeviceMeta) (app.TokenResult, error) {
				if token != tc.token {
					t.Errorf("VerifyEmail token = %q, want %q", token, tc.token)
				}
				return okTokens(true), tc.err
			}}
			h := handlers.NewAuthHandler(stub, false, 0)
			rr := httptest.NewRecorder()
			h.VerifyEmail(rr, jsonRequest(t, http.MethodPost, "/auth/verify-email", map[string]string{"token": tc.token}))
			if tc.status == http.StatusOK {
				if rr.Code != http.StatusOK || cookieByName(rr.Result().Cookies(), "access_token") == nil {
					t.Fatalf("status = %d, want 200 with session cookies", rr.Code)
				}
				return
			}
			assertError(t, rr, tc.status, tc.code)
		})
	}
}

// TestResendVerification_Success exercises the handler through the real
// Authenticate middleware so the user is populated in the request context the
// same way it is in production.
func TestResendVerification_Success(t *testing.T) {
	t.Parallel()
	userID := uuid.New()
	called := false
	stub := &stubAuthService{
		resendFn: func(_ context.Context, id uuid.UUID) error {
			called = id == userID
			return nil
		},
	}
	h := handlers.NewAuthHandler(stub, false, 0)

	fetcher := &handlerUserFetcher{user: db.User{ID: userID, Email: "a@b.com", EmailVerified: false}}
	protected := middleware.Authenticate(fetcher, testJWTSecret)(http.HandlerFunc(h.ResendVerification))

	tp, err := auth.IssueAccessToken(userID, "a@b.com", testJWTSecret, 15*time.Minute)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/auth/resend-verification", nil)
	req.AddCookie(&http.Cookie{Name: "access_token", Value: tp.AccessToken})
	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)

	if !called {
		t.Error("ResendVerification service method not called with the authenticated user id")
	}
	if rr.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rr.Code)
	}
}

// handlerUserFetcher satisfies middleware.UserFetcher for context population.
type handlerUserFetcher struct {
	user db.User
	err  error
}

func (f *handlerUserFetcher) GetUserByID(context.Context, uuid.UUID) (db.User, error) {
	return f.user, f.err
}
