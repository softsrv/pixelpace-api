package middleware

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/softsrv/pixelpace-api/internal/auth"
	"github.com/softsrv/pixelpace-api/internal/db"
)

type userContextKey struct{}

// UserFetcher is satisfied by *db.Queries.
type UserFetcher interface {
	GetUserByID(ctx context.Context, id uuid.UUID) (db.User, error)
}

// SessionRefresher renews an expired session from the request's refresh
// token: it sets fresh auth cookies on w and returns the new access token, or
// reports false when the session cannot be renewed. *handlers.AuthHandler
// implements it.
type SessionRefresher interface {
	RefreshSession(w http.ResponseWriter, r *http.Request) (accessToken string, ok bool)
}

// AuthOption configures Authenticate.
type AuthOption func(*authConfig)

type authConfig struct {
	refresher SessionRefresher
}

// WithSessionRefresh makes Authenticate renew a missing, expired or invalid
// access token from the refresh token before turning the request away, so a
// user whose session is still alive never sees the login page.
func WithSessionRefresh(r SessionRefresher) AuthOption {
	return func(c *authConfig) { c.refresher = r }
}

// Authenticate validates the JWT from either the cookie or Authorization header,
// loads the user, and attaches it to the request context. With
// WithSessionRefresh, a request without a valid access token is first renewed
// from its refresh token, and goes through if that succeeds.
func Authenticate(queries UserFetcher, jwtSecret string, opts ...AuthOption) func(http.Handler) http.Handler {
	var cfg authConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, err := auth.ValidateAccessToken(extractToken(r), jwtSecret)
			if err != nil && cfg.refresher != nil {
				if token, ok := cfg.refresher.RefreshSession(w, r); ok {
					claims, err = auth.ValidateAccessToken(token, jwtSecret)
				}
			}
			if err != nil {
				respondUnauthorized(w, r)
				return
			}

			userID, err := uuid.Parse(claims.Subject)
			if err != nil {
				slog.WarnContext(r.Context(), "auth: invalid user id in token claims", "subject", claims.Subject, "error", err)
				respondUnauthorized(w, r)
				return
			}

			user, err := queries.GetUserByID(r.Context(), userID)
			if err != nil {
				slog.WarnContext(r.Context(), "auth: get user by id", "user_id", userID, "error", err)
				respondUnauthorized(w, r)
				return
			}

			ctx := context.WithValue(r.Context(), userContextKey{}, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// UserFromContext retrieves the authenticated user from context.
func UserFromContext(ctx context.Context) (db.User, bool) {
	u, ok := ctx.Value(userContextKey{}).(db.User)
	return u, ok
}

// extractToken reads the JWT from the access_token cookie or Authorization header.
func extractToken(r *http.Request) string {
	if cookie, err := r.Cookie("access_token"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	if hdr := r.Header.Get("Authorization"); strings.HasPrefix(hdr, "Bearer ") {
		return strings.TrimPrefix(hdr, "Bearer ")
	}
	return ""
}

// RequireEmailVerified rejects requests from authenticated users whose email
// address has not yet been verified with 403 and the error code
// "email_not_verified", so clients can send the user to verify it.
// Must be applied after Authenticate (which populates the user context).
func RequireEmailVerified(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok || !user.EmailVerified {
			writeJSONError(w, http.StatusForbidden, "email_not_verified", "Verify your email address to continue.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func respondUnauthorized(w http.ResponseWriter, _ *http.Request) {
	writeJSONError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
}

// writeJSONError writes the API's error body: {"error": code, "message": message}.
func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "message": message})
}
