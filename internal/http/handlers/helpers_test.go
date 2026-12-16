package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/softsrv/pixelpace-api/internal/auth"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

const testJWTSecret = "handler-test-secret-at-least-32-bytes-long!!"

// serveAuthenticated runs endpoint behind the real auth middleware as user.
func serveAuthenticated(t *testing.T, user db.User, endpoint http.Handler, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	token, err := auth.IssueAccessToken(user.ID, user.Email, testJWTSecret, 15*time.Minute)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: "access_token", Value: token.AccessToken})
	rr := httptest.NewRecorder()
	middleware.Authenticate(&handlerUserFetcher{user: user}, testJWTSecret)(endpoint).ServeHTTP(rr, req)
	return rr
}

// jsonRequest builds a request whose body is body encoded as JSON (no body
// when body is nil).
func jsonRequest(t *testing.T, method, target string, body any) *http.Request {
	t.Helper()
	if body == nil {
		return httptest.NewRequest(method, target, nil)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode request body: %v", err)
	}
	req := httptest.NewRequest(method, target, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	return req
}

// decodeJSON decodes a recorded response body into a T.
func decodeJSON[T any](t *testing.T, rr *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode response %q: %v", rr.Body.String(), err)
	}
	return v
}

// apiError is the API's error body.
type apiError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// assertError checks a response is status with error code code.
func assertError(t *testing.T, rr *httptest.ResponseRecorder, status int, code string) apiError {
	t.Helper()
	if rr.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rr.Code, status, rr.Body.String())
	}
	e := decodeJSON[apiError](t, rr)
	if code != "" && e.Error != code {
		t.Fatalf("error = %q, want %q (body %s)", e.Error, code, rr.Body.String())
	}
	return e
}
