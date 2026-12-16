package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/mssola/useragent"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
)

// authServicer defines the subset of app.AuthService that AuthHandler requires.
// Accepting an interface (rather than the concrete type) makes the handler
// independently testable without a real database or SMTP server.
type authServicer interface {
	Register(ctx context.Context, email, password string) (db.User, error)
	Login(ctx context.Context, email, password string, meta app.DeviceMeta) (app.TokenResult, error)
	Logout(ctx context.Context, rawRefreshToken string) error
	Refresh(ctx context.Context, rawRefreshToken string, meta app.DeviceMeta) (app.TokenResult, error)
	RequestPasswordReset(ctx context.Context, rawEmail string) error
	CompletePasswordReset(ctx context.Context, rawToken, newPassword string) error
	VerifyEmail(ctx context.Context, rawToken string, meta app.DeviceMeta) (app.TokenResult, error)
	ResendVerification(ctx context.Context, userID uuid.UUID) error
}

// AuthHandler groups all authentication HTTP handlers.
type AuthHandler struct {
	auth              authServicer
	secure            bool // true in production (Secure cookie flag)
	trustedProxyCount int  // number of trusted reverse-proxy hops for client-IP extraction
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(authSvc authServicer, secure bool, trustedProxyCount int) *AuthHandler {
	return &AuthHandler{
		auth:              authSvc,
		secure:            secure,
		trustedProxyCount: trustedProxyCount,
	}
}

// ── Requests ──────────────────────────────────────────────────────────────────

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type emailRequest struct {
	Email string `json:"email"`
}

type resetPasswordRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

type tokenRequest struct {
	Token string `json:"token"`
}

// sessionResponse answers every request that signs the browser in. The
// tokens themselves travel only in httpOnly cookies; the access token is also
// returned for clients that send it as a bearer token instead.
type sessionResponse struct {
	AccessToken          string    `json:"access_token"`
	AccessTokenExpiresAt time.Time `json:"access_token_expires_at"`
	EmailVerified        bool      `json:"email_verified"`
}

func newSessionResponse(result app.TokenResult) sessionResponse {
	return sessionResponse{
		AccessToken:          result.AccessToken,
		AccessTokenExpiresAt: result.AccessTokenExpiry,
		EmailVerified:        result.EmailVerified,
	}
}

// ── Actions ───────────────────────────────────────────────────────────────────

// Register creates the account and signs the new user in, so they are
// authenticated when they reach the verify-email page. 201 with the session;
// 422 when the email or password is refused.
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}

	if _, err := h.auth.Register(r.Context(), req.Email, req.Password); err != nil {
		slog.WarnContext(r.Context(), "register failed", "error", err)
		writeError(w, http.StatusUnprocessableEntity, "registration_refused", err.Error())
		return
	}

	meta := h.deviceMeta(r)
	meta.ReplacesRefreshTokens = presentedRefreshTokens(r)
	result, err := h.auth.Login(r.Context(), req.Email, req.Password, meta)
	if err != nil {
		// Registration succeeded: the user can still sign in from the login page.
		slog.Error("auto-login after register", "error", err)
		writeJSON(w, http.StatusCreated, sessionResponse{})
		return
	}

	h.setTokenCookies(w, result)
	writeJSON(w, http.StatusCreated, newSessionResponse(result))
}

// Login signs the user in. 200 with the session; 401 for a wrong email or
// password; 423 while the account is locked.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}

	meta := h.deviceMeta(r)
	meta.ReplacesRefreshTokens = presentedRefreshTokens(r)
	result, err := h.auth.Login(r.Context(), req.Email, req.Password, meta)
	if err != nil {
		slog.WarnContext(r.Context(), "login failed", "error", err)
		if errors.Is(err, app.ErrAccountLocked) {
			writeError(w, http.StatusLocked, "account_locked", err.Error())
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid_credentials", err.Error())
		return
	}

	h.setTokenCookies(w, result)
	writeJSON(w, http.StatusOK, newSessionResponse(result))
}

// Logout revokes the browser's session and clears its cookies. It always
// answers 204, signed in or not.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("refresh_token"); err == nil {
		if logoutErr := h.auth.Logout(r.Context(), cookie.Value); logoutErr != nil {
			slog.WarnContext(r.Context(), "logout: revoke refresh token", "error", logoutErr)
		}
	}
	clearAuthCookies(w, h.secure)
	w.WriteHeader(http.StatusNoContent)
}

// Refresh issues a new access token from the refresh token cookie.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("refresh_token")
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	meta := h.deviceMeta(r)
	result, err := h.auth.Refresh(r.Context(), cookie.Value, meta)
	if err != nil {
		slog.WarnContext(r.Context(), "token refresh failed", "error", err)
		clearAuthCookies(w, h.secure)
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	h.setTokenCookies(w, result)
	writeJSON(w, http.StatusOK, newSessionResponse(result))
}

// forgotPasswordMessage is the one answer to a reset request, whether or not
// the email is registered, so the response cannot be used to find accounts.
const forgotPasswordMessage = "If that email is registered, a reset link has been sent."

func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req emailRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}

	// Error is intentionally not returned to the caller (prevents email enumeration),
	// but we log it so server-side failures don't go unnoticed.
	if err := h.auth.RequestPasswordReset(r.Context(), req.Email); err != nil {
		slog.ErrorContext(r.Context(), "request password reset", "error", err)
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"message": forgotPasswordMessage})
}

// ResetPassword sets a new password from an emailed reset token. 204 on
// success; 400 for a missing, expired or used token; 422 for a refused password.
func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}

	if err := h.auth.CompletePasswordReset(r.Context(), req.Token, req.Password); err != nil {
		slog.WarnContext(r.Context(), "reset password failed", "error", err)
		if errors.Is(err, app.ErrTokenNotFound) || errors.Is(err, app.ErrTokenExpired) || errors.Is(err, app.ErrTokenUsed) {
			writeError(w, http.StatusBadRequest, "invalid_token", err.Error())
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "password_refused", err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// VerifyEmail redeems the token from the verification link and signs the user
// in. No session is required: the token itself is the credential. 200 with
// the session; 410 for an expired token; 400 for an unknown or used one.
func (h *AuthHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "invalid_token", "The verification link is missing its token.")
		return
	}

	meta := h.deviceMeta(r)
	meta.ReplacesRefreshTokens = presentedRefreshTokens(r)
	result, err := h.auth.VerifyEmail(r.Context(), req.Token, meta)
	if err != nil {
		slog.WarnContext(r.Context(), "verify email failed", "error", err)
		if errors.Is(err, app.ErrTokenExpired) {
			writeError(w, http.StatusGone, "token_expired", "Your verification link has expired.")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_token", "This verification link is not valid.")
		return
	}

	h.setTokenCookies(w, result)
	writeJSON(w, http.StatusOK, newSessionResponse(result))
}

// ResendVerification issues a fresh verification link to the authenticated
// user. 204 when sent; 409 when already verified; 429 with
// retry_after_minutes while the last link is too recent.
func (h *AuthHandler) ResendVerification(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}

	if err := h.auth.ResendVerification(r.Context(), user.ID); err != nil {
		if errors.Is(err, app.ErrEmailAlreadyVerified) {
			writeError(w, http.StatusConflict, "already_verified", "Your email is already verified.")
			return
		}
		var rlErr app.RateLimitedError
		if errors.As(err, &rlErr) {
			mins := int(time.Until(rlErr.RetryAt).Minutes()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(mins*60))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":               "rate_limited",
				"message":             fmt.Sprintf("You can request a new link in %d minute(s).", mins),
				"retry_after_minutes": mins,
			})
			return
		}
		slog.WarnContext(r.Context(), "resend verification failed", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "Could not send a new link. Please try again.")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (h *AuthHandler) setTokenCookies(w http.ResponseWriter, result app.TokenResult) {
	http.SetCookie(w, &http.Cookie{
		Name:     "access_token",
		Value:    result.AccessToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  result.AccessTokenExpiry,
	})
	// Path "/" so every request carries it: Authenticate refreshes an expired
	// session from it on whatever page the user opens.
	http.SetCookie(w, &http.Cookie{
		Name:     "refresh_token",
		Value:    result.RefreshToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  result.RefreshTokenExpiry,
	})
	clearLegacyRefreshCookie(w, h.secure)
}

// RefreshSession renews the session from the request's refresh_token cookie:
// it issues a new access token, slides the session's expiry, sets both
// cookies on w and returns the access token. It reports false when there is
// no usable refresh token. A refresh token the server rejects (unknown,
// revoked or expired) also has the auth cookies cleared; a failure of the
// server itself leaves them, so a transient fault does not log the user out.
// It satisfies middleware.SessionRefresher.
func (h *AuthHandler) RefreshSession(w http.ResponseWriter, r *http.Request) (string, bool) {
	cookie, err := r.Cookie("refresh_token")
	if err != nil || cookie.Value == "" {
		return "", false
	}
	result, err := h.auth.Refresh(r.Context(), cookie.Value, h.deviceMeta(r))
	if err != nil {
		if errors.Is(err, app.ErrTokenNotFound) || errors.Is(err, app.ErrTokenRevoked) || errors.Is(err, app.ErrTokenExpired) {
			clearAuthCookies(w, h.secure)
		} else {
			slog.WarnContext(r.Context(), "session refresh failed", "error", err)
		}
		return "", false
	}
	h.setTokenCookies(w, result)
	return result.AccessToken, true
}

// presentedRefreshTokens returns the refresh token cookies the request
// carries. Login and email verification pass them on so the new session
// replaces the one this browser already had. There can be more than one: a
// browser may still hold a legacy Path=/auth cookie next to the Path=/ one.
func presentedRefreshTokens(r *http.Request) []string {
	var tokens []string
	for _, c := range r.CookiesNamed("refresh_token") {
		if c.Value != "" {
			tokens = append(tokens, c.Value)
		}
	}
	return tokens
}

// deviceMeta extracts client IP and user-agent metadata from the request.
// Client-IP extraction goes through middleware.ClientIP, which only trusts
// X-Forwarded-For when the service is configured behind trusted proxies — so
// the stored IP can't be spoofed in a direct-to-internet deployment.
func (h *AuthHandler) deviceMeta(r *http.Request) app.DeviceMeta {
	var addr *netip.Addr

	if parsed, err := netip.ParseAddr(middleware.ClientIP(r, h.trustedProxyCount)); err == nil {
		addr = &parsed
	}

	ua := useragent.New(r.UserAgent())
	browser, _ := ua.Browser()
	os := ua.OS()
	deviceName := browser
	if os != "" && browser != "" {
		deviceName = browser + " on " + os
	}

	return app.DeviceMeta{
		DeviceName: deviceName,
		IPAddress:  addr,
		UserAgent:  r.UserAgent(),
	}
}
