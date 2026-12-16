package http

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/concept2"
	"github.com/softsrv/pixelpace-api/internal/http/handlers"
	"github.com/softsrv/pixelpace-api/internal/http/middleware"
	"github.com/softsrv/pixelpace-api/internal/realtime"
)

// RouterConfig holds all dependencies required to build the router.
type RouterConfig struct {
	Queries        middleware.UserFetcher
	Pool           handlers.DBPinger
	AuthSvc        *app.AuthService
	UserSvc        *app.UserService
	RoomSvc        *app.RoomService
	RaceSvc        *app.RaceService
	Broadcaster    realtime.Broadcaster
	QuickMatchSvc  *app.QuickMatchService
	FriendSvc      *app.FriendService
	LeaderboardSvc *app.LeaderboardService
	// Concept2Svc stores Concept2 Logbook connections and owns token sealing,
	// so no handler sees the key. nil disables Concept2: /me reports it off
	// and the /me/concept2* routes answer 404.
	Concept2Svc *app.Concept2Service
	// Concept2Client is the Logbook OAuth client; nil when Concept2 is disabled.
	Concept2Client *concept2.Client
	JWTSecret      string
	// WebBaseURL is the web app's public origin. It prefixes shareable join
	// links and is where the Concept2 connect flow returns the browser to.
	WebBaseURL string
	// AllowedOrigins are the browser origins (scheme://host[:port]) whose
	// pages may call the API with the user's session: the web app's origin
	// and any others it is served from.
	AllowedOrigins    []string
	Secure            bool // true in production
	DevMode           bool // true outside production
	TrustedProxyCount int
}

// Router wraps the HTTP handler and provides lifecycle coordination for background tasks.
type Router struct {
	http.Handler
	roomH *handlers.RoomHandler
}

var _ http.Handler = (*Router)(nil)

// Wait blocks until every race begin launched by Start has finished.
func (r *Router) Wait() {
	if r.roomH != nil {
		r.roomH.Wait()
	}
}

// ResumeRaces relaunches end-of-race watching for every race left in
// progress by a previous run of the server. Call it once at startup.
func (r *Router) ResumeRaces() error {
	if r.roomH == nil {
		return nil
	}
	return r.roomH.ResumeRaces()
}

// NewRouter builds and returns the main http.Handler with all routes and middleware.
// ctx controls the lifetime of background goroutines (rate-limiter sweepers and race begins); it
// should be cancelled during application shutdown after the HTTP server drains.
func NewRouter(ctx context.Context, cfg RouterConfig) *Router {
	mux := http.NewServeMux()

	// ── Handlers ──────────────────────────────────────────────────────────────
	authH := handlers.NewAuthHandler(cfg.AuthSvc, cfg.Secure, cfg.TrustedProxyCount)
	sessH := handlers.NewSessionHandler(cfg.UserSvc, cfg.Secure)
	friendH := handlers.NewFriendHandler(cfg.FriendSvc)
	leaderboardH := handlers.NewLeaderboardHandler(cfg.LeaderboardSvc)
	profileH := handlers.NewProfileHandler(cfg.AuthSvc, cfg.UserSvc, cfg.Secure)
	profileH.SetDevMode(cfg.DevMode)
	concept2Enabled := cfg.Concept2Svc != nil && cfg.Concept2Client != nil
	profileH.SetConcept2Enabled(concept2Enabled)
	// With Concept2 disabled every /me/concept2* route answers 404.
	notFound := func(w http.ResponseWriter, _ *http.Request) {
		handlers.WriteError(w, http.StatusNotFound, "not_found", "")
	}
	concept2Status, concept2Connect, concept2Callback, concept2Disconnect, concept2AutoPost :=
		notFound, notFound, notFound, notFound, notFound
	if concept2Enabled {
		concept2H := handlers.NewConcept2Handler(cfg.Concept2Svc, cfg.Concept2Client, cfg.Secure, cfg.WebBaseURL)
		concept2Status, concept2Connect = concept2H.Status, concept2H.Connect
		concept2Callback, concept2Disconnect = concept2H.Callback, concept2H.Disconnect
		concept2AutoPost = concept2H.AutoPost
	}
	roomH := handlers.NewRoomHandler(ctx, cfg.RoomSvc, cfg.RaceSvc)
	racePageH := handlers.NewRacePageHandler(cfg.RaceSvc)
	lobbyH := handlers.NewLobbyHandler(cfg.RoomSvc, cfg.WebBaseURL)
	var wsOrigins []string
	for _, o := range cfg.AllowedOrigins {
		if host := middleware.OriginHost(o); host != "" {
			wsOrigins = append(wsOrigins, host)
		}
	}
	raceWSH := handlers.NewRaceWSHandler(cfg.RaceSvc, cfg.RaceSvc, cfg.Broadcaster, wsOrigins...)
	quickMatchH := handlers.NewQuickMatchHandler(cfg.QuickMatchSvc)

	// ── Rate limiters ─────────────────────────────────────────────────────────
	// Each limiter spawns a sweep goroutine that exits when ctx is cancelled.
	ipKey := middleware.IPKeyFunc(cfg.TrustedProxyCount)
	loginRL := middleware.NewRateLimiter(ctx, 5, 15*time.Minute, ipKey)
	registerRL := middleware.NewRateLimiter(ctx, 3, time.Hour, ipKey)
	refreshRL := middleware.NewRateLimiter(ctx, 10, time.Minute, middleware.CookieRefreshTokenKeyFunc)
	forgotRL := middleware.NewRateLimiter(ctx, 3, time.Hour, middleware.JSONEmailKeyFunc)
	resetRL := middleware.NewRateLimiter(ctx, 5, time.Hour, ipKey)
	verifyRL := middleware.NewRateLimiter(ctx, 10, time.Hour, ipKey)

	// A lapsed access token is renewed from the refresh token, so an active
	// session never has to sign in again. Off only when no AuthService is
	// configured (router tests).
	var authOpts []middleware.AuthOption
	if cfg.AuthSvc != nil {
		authOpts = append(authOpts, middleware.WithSessionRefresh(authH))
	}
	authMW := middleware.Authenticate(cfg.Queries, cfg.JWTSecret, authOpts...)
	verifiedMW := func(h http.Handler) http.Handler { return authMW(middleware.RequireEmailVerified(h)) }
	verified := func(h http.HandlerFunc) http.Handler { return verifiedMW(h) }
	authed := func(h http.HandlerFunc) http.Handler { return authMW(h) }

	// ── Public routes ─────────────────────────────────────────────────────────
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"pixelpace-api"}` + "\n"))
	})
	mux.HandleFunc("/", notFound)
	mux.HandleFunc("GET /health", handlers.HandleLiveness)
	mux.HandleFunc("GET /ready", handlers.HandleReadiness(cfg.Pool))

	mux.Handle("POST /auth/login", loginRL.Middleware(http.HandlerFunc(authH.Login)))
	mux.Handle("POST /auth/register", registerRL.Middleware(http.HandlerFunc(authH.Register)))
	mux.Handle("POST /auth/refresh", refreshRL.Middleware(http.HandlerFunc(authH.Refresh)))
	mux.Handle("POST /auth/forgot-password", forgotRL.Middleware(http.HandlerFunc(authH.ForgotPassword)))
	mux.Handle("POST /auth/reset-password", resetRL.Middleware(http.HandlerFunc(authH.ResetPassword)))
	// The token from the emailed link is the credential: no session needed.
	mux.Handle("POST /auth/verify-email", verifyRL.Middleware(http.HandlerFunc(authH.VerifyEmail)))
	// Logout needs no live session: it revokes whatever refresh token the
	// browser presents and clears the cookies either way.
	mux.HandleFunc("POST /auth/logout", authH.Logout)

	// ── Account ───────────────────────────────────────────────────────────────
	mux.Handle("POST /auth/resend-verification", authed(authH.ResendVerification))
	mux.Handle("GET /auth/sessions", verified(sessH.ListSessions))
	mux.Handle("DELETE /auth/sessions/{id}", verified(sessH.RevokeSession))

	// /me is open to unverified users: it is how clients learn the email
	// still needs verifying.
	mux.Handle("GET /me", authed(profileH.Me))
	mux.Handle("PUT /me/display-name", verified(profileH.SetDisplayName))
	mux.Handle("POST /me/password", verified(profileH.ChangePassword))
	mux.Handle("DELETE /me", verified(profileH.DeleteAccount))
	mux.Handle("GET /me/concept2", verified(concept2Status))
	// Connect and callback are browser navigations, not API calls: connect
	// redirects to Concept2, whose callback lands back here and redirects to
	// the web app's profile page.
	mux.Handle("GET /me/concept2/connect", verified(concept2Connect))
	mux.Handle("GET /me/concept2/callback", verified(concept2Callback))
	mux.Handle("POST /me/concept2/disconnect", verified(concept2Disconnect))
	mux.Handle("PUT /me/concept2/auto-post", verified(concept2AutoPost))

	// ── Friends and leaderboards ──────────────────────────────────────────────
	mux.Handle("POST /friends/requests", authed(friendH.Send))
	mux.Handle("GET /friends/requests", authed(friendH.ListRequests))
	mux.Handle("POST /friends/requests/{id}/accept", authed(friendH.Accept))
	mux.Handle("POST /friends/requests/{id}/reject", authed(friendH.Reject))
	mux.Handle("GET /friends", authed(friendH.ListFriends))
	mux.Handle("GET /leaderboard", authed(leaderboardH.Leaderboard))

	// ── Rooms and races ───────────────────────────────────────────────────────
	mux.Handle("GET /race-types", verified(lobbyH.RaceTypes))

	mux.Handle("POST /quick-match", verified(quickMatchH.Enqueue))
	mux.Handle("POST /quick-match/leave", verified(quickMatchH.Leave))
	mux.Handle("POST /quick-match/match", verified(quickMatchH.Match))

	mux.Handle("POST /rooms", verified(roomH.Create))
	mux.Handle("POST /rooms/join", verified(roomH.Join))
	mux.Handle("GET /rooms/{id}", verified(roomH.Roster))
	mux.Handle("GET /rooms/{id}/lobby", verified(lobbyH.Lobby))
	mux.Handle("POST /rooms/{id}/leave", verified(roomH.Leave))
	mux.Handle("POST /rooms/{id}/kick", verified(roomH.Kick))
	mux.Handle("POST /rooms/{id}/ready", verified(roomH.MarkReady))
	mux.Handle("POST /rooms/{id}/unready", verified(lobbyH.MarkUnready))
	mux.Handle("POST /rooms/{id}/start", verified(roomH.Start))
	mux.Handle("PUT /rooms/{id}/race-type", verified(lobbyH.ChangePreset))
	mux.Handle("POST /rooms/{id}/invites", verified(lobbyH.Invite))
	mux.Handle("GET /rooms/{id}/race", verified(racePageH.Race))
	mux.Handle("GET /rooms/{id}/race/status", verified(racePageH.Status))
	mux.Handle("POST /rooms/{id}/race/ready", verified(racePageH.Ready))
	mux.Handle("GET /rooms/{id}/race/results", verified(racePageH.Results))
	mux.Handle("GET /invites", verified(lobbyH.Invites))
	mux.Handle("POST /invites/{id}/accept", verified(lobbyH.AcceptInvite))
	mux.Handle("POST /invites/{id}/decline", verified(lobbyH.DeclineInvite))
	mux.Handle("GET /races/{id}/ws", authed(raceWSH.Serve))

	// ── Global middleware chain ───────────────────────────────────────────────
	// The browser calls the API from the web app's origin, so that origin is
	// trusted for state-changing requests; any other cross-origin request
	// that changes state is refused (CSRF protection), whatever CORS allows.
	cop := http.NewCrossOriginProtection()
	for _, o := range cfg.AllowedOrigins {
		if o = middleware.NormalizeOrigin(o); o != "" {
			if err := cop.AddTrustedOrigin(o); err != nil {
				slog.Warn("ignoring allowed origin", "origin", o, "error", err)
			}
		}
	}
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		handlers.WriteError(w, http.StatusForbidden, "cross_origin_request", "Cross-origin request refused.")
	}))

	// BodyLimit is innermost so it wraps r.Body before any handler reads it.
	handler := middleware.RequestID(
		middleware.Logging(
			middleware.SecurityHeaders(cfg.Secure,
				middleware.CORS(cfg.AllowedOrigins)(
					cop.Handler(
						middleware.BodyLimit(middleware.DefaultMaxBodyBytes)(mux),
					),
				),
			),
		),
	)
	return &Router{Handler: handler, roomH: roomH}
}
