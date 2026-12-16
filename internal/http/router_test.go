package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/auth"
	"github.com/softsrv/pixelpace-api/internal/concept2"
	"github.com/softsrv/pixelpace-api/internal/db"
)

const routerTestJWTSecret = "router-test-secret-at-least-32-bytes-long!!"

// routerTestWebOrigin is the web app's origin in these tests.
const routerTestWebOrigin = "http://localhost:8080"

type routerUserFetcher struct {
	user db.User
	err  error
}

func (f routerUserFetcher) GetUserByID(context.Context, uuid.UUID) (db.User, error) {
	if f.err != nil {
		return db.User{}, f.err
	}
	return f.user, nil
}

// routerError is the API's error body.
type routerError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func decodeRouterError(t *testing.T, rr *httptest.ResponseRecorder) routerError {
	t.Helper()
	if got := rr.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json (body %q)", got, rr.Body.String())
	}
	var e routerError
	if err := json.Unmarshal(rr.Body.Bytes(), &e); err != nil {
		t.Fatalf("decode error body %q: %v", rr.Body.String(), err)
	}
	return e
}

func issueRouterToken(t *testing.T, user db.User) string {
	t.Helper()
	token, err := auth.IssueAccessToken(user.ID, user.Email, routerTestJWTSecret, 15*time.Minute)
	if err != nil {
		t.Fatalf("issue access token: %v", err)
	}
	return token.AccessToken
}

// concept2Enabled returns router config that enables Concept2. The service
// and client are never reached by these tests: middleware refuses first.
func concept2Enabled(cfg RouterConfig) RouterConfig {
	cfg.Concept2Svc = app.NewConcept2Service(nil, app.Concept2ServiceConfig{})
	cfg.Concept2Client = concept2.New("https://log-dev.concept2.invalid", "id", "secret", "http://localhost:8081/me/concept2/callback")
	return cfg
}

// verifiedRoutes are the routes only a signed-in user with a verified email
// may use.
func verifiedRoutes() []struct{ method, path string } {
	id := uuid.NewString()
	return []struct{ method, path string }{
		{http.MethodPost, "/rooms"},
		{http.MethodPost, "/rooms/join"},
		{http.MethodGet, "/rooms/" + id},
		{http.MethodGet, "/rooms/" + id + "/lobby"},
		{http.MethodPost, "/rooms/" + id + "/leave"},
		{http.MethodPost, "/rooms/" + id + "/kick"},
		{http.MethodPost, "/rooms/" + id + "/ready"},
		{http.MethodPost, "/rooms/" + id + "/start"},
		{http.MethodGet, "/rooms/" + id + "/race"},
		{http.MethodGet, "/race-types"},
		{http.MethodPost, "/quick-match"},
		{http.MethodGet, "/invites"},
		{http.MethodGet, "/auth/sessions"},
		{http.MethodPut, "/me/display-name"},
		{http.MethodPost, "/me/password"},
		{http.MethodDelete, "/me"},
		{http.MethodGet, "/me/concept2"},
		{http.MethodGet, "/me/concept2/connect"},
		{http.MethodGet, "/me/concept2/callback"},
		{http.MethodPost, "/me/concept2/disconnect"},
		{http.MethodPut, "/me/concept2/auto-post"},
	}
}

// Anonymous callers get 401 unauthenticated and unverified users 403
// email_not_verified, as JSON: the API never redirects to a page.
func TestVerifiedRoutesRefuseAnonymousAndUnverified(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	user := db.User{ID: uuid.New(), Email: "unverified@example.com", EmailVerified: false}
	token := issueRouterToken(t, user)
	// No services: the middleware must refuse before any is used.
	h := NewRouter(ctx, concept2Enabled(RouterConfig{
		Queries:   routerUserFetcher{user: user},
		JWTSecret: routerTestJWTSecret,
	}))
	for _, route := range verifiedRoutes() {
		for _, authenticated := range []bool{false, true} {
			name, wantStatus, wantCode := route.method+" "+route.path+"/anonymous", http.StatusUnauthorized, "unauthenticated"
			if authenticated {
				name, wantStatus, wantCode = route.method+" "+route.path+"/unverified", http.StatusForbidden, "email_not_verified"
			}
			t.Run(name, func(t *testing.T) {
				req := httptest.NewRequest(route.method, route.path, nil)
				if authenticated {
					req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
				}
				rr := httptest.NewRecorder()
				h.ServeHTTP(rr, req)
				if rr.Code != wantStatus {
					t.Fatalf("status = %d, want %d (body %q)", rr.Code, wantStatus, rr.Body.String())
				}
				if e := decodeRouterError(t, rr); e.Error != wantCode {
					t.Errorf("error = %q, want %q", e.Error, wantCode)
				}
				if loc := rr.Header().Get("Location"); loc != "" {
					t.Errorf("Location = %q, want none", loc)
				}
			})
		}
	}
}

// CLM-10: with Concept2 disabled a verified user gets 404 from every
// /me/concept2* route and is never redirected toward Concept2.
func TestConcept2RoutesNotFoundWhenDisabled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	user := db.User{ID: uuid.New(), Email: "rower@example.com", EmailVerified: true}
	token := issueRouterToken(t, user)
	h := NewRouter(ctx, RouterConfig{
		Queries:   routerUserFetcher{user: user},
		JWTSecret: routerTestJWTSecret,
	})
	for _, route := range verifiedRoutes() {
		if !strings.HasPrefix(route.path, "/me/concept2") {
			continue
		}
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			req := httptest.NewRequest(route.method, route.path, nil)
			req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusNotFound {
				t.Errorf("status = %d, want %d", rr.Code, http.StatusNotFound)
			}
			if got := rr.Header().Get("Location"); got != "" {
				t.Errorf("Location = %q, want none", got)
			}
		})
	}
}

func TestRouterWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := NewRouter(ctx, RouterConfig{})
	// Wait should return cleanly when no in-flight begins exist.
	r.Wait()
}

// The API serves no pages: its root names it, and unknown paths are a JSON 404.
func TestRootAndUnknownRoutes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewRouter(ctx, RouterConfig{JWTSecret: routerTestJWTSecret})

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"pixelpace-api"`) {
		t.Fatalf("GET / = %d %q, want 200 naming the API", rr.Code, rr.Body.String())
	}

	for _, path := range []string{"/nope", "/dashboard", "/static/css/app.css"} {
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", path, rr.Code)
		}
		if e := decodeRouterError(t, rr); e.Error != "not_found" {
			t.Errorf("GET %s error = %q, want not_found", path, e.Error)
		}
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /health status = %d, want 200", rr.Code)
	}
}

// The web app's origin may call the API with credentials and read the
// answer; a preflight from it is answered. Any other origin gets no CORS
// headers.
func TestCORSAllowsOnlyTheWebOrigin(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewRouter(ctx, RouterConfig{JWTSecret: routerTestJWTSecret, AllowedOrigins: []string{routerTestWebOrigin + "/"}})

	preflight := httptest.NewRequest(http.MethodOptions, "/auth/login", nil)
	preflight.Header.Set("Origin", routerTestWebOrigin)
	preflight.Header.Set("Access-Control-Request-Method", http.MethodPost)
	preflight.Header.Set("Access-Control-Request-Headers", "content-type")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, preflight)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", rr.Code)
	}
	for header, want := range map[string]string{
		"Access-Control-Allow-Origin":      routerTestWebOrigin,
		"Access-Control-Allow-Credentials": "true",
	} {
		if got := rr.Header().Get(header); got != want {
			t.Errorf("preflight %s = %q, want %q", header, got, want)
		}
	}
	if got := rr.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(strings.ToLower(got), "content-type") {
		t.Errorf("Access-Control-Allow-Headers = %q, want Content-Type allowed", got)
	}

	get := httptest.NewRequest(http.MethodGet, "/health", nil)
	get.Header.Set("Origin", routerTestWebOrigin)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, get)
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != routerTestWebOrigin {
		t.Errorf("GET Access-Control-Allow-Origin = %q, want %q", got, routerTestWebOrigin)
	}

	other := httptest.NewRequest(http.MethodGet, "/health", nil)
	other.Header.Set("Origin", "https://evil.example")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, other)
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("other origin Access-Control-Allow-Origin = %q, want none", got)
	}
}

// A state-changing request from another origin is refused before any handler
// runs; the same request from the web app's origin reaches the route.
func TestCrossOriginProtection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewRouter(ctx, RouterConfig{JWTSecret: routerTestJWTSecret, AllowedOrigins: []string{routerTestWebOrigin}})

	for _, tc := range []struct {
		origin     string
		wantStatus int
	}{
		{"https://evil.example", http.StatusForbidden},
		// Reaches the logout handler, which needs no session.
		{routerTestWebOrigin, http.StatusNoContent},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://localhost:8081/auth/logout", nil)
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rr.Code, tc.wantStatus, rr.Body.String())
			}
			if tc.wantStatus == http.StatusForbidden {
				if e := decodeRouterError(t, rr); e.Error != "cross_origin_request" {
					t.Errorf("error = %q, want cross_origin_request", e.Error)
				}
			}
		})
	}
}
