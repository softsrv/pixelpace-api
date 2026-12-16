package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	// Embed the IANA timezone database: the distroless runtime image has no
	// zoneinfo, and Concept2 connections store the user's IANA timezone.
	_ "time/tzdata"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"

	"github.com/softsrv/pixelpace-api/internal/app"
	"github.com/softsrv/pixelpace-api/internal/concept2"
	"github.com/softsrv/pixelpace-api/internal/db"
	"github.com/softsrv/pixelpace-api/internal/email"
	internalhttp "github.com/softsrv/pixelpace-api/internal/http"
	"github.com/softsrv/pixelpace-api/internal/http/handlers"
	"github.com/softsrv/pixelpace-api/internal/realtime"
)

func main() {
	// `api migrate ...` applies the embedded migrations and exits; with no
	// arguments the binary runs the server.
	if len(os.Args) > 1 {
		if os.Args[1] != "migrate" {
			fmt.Fprintf(os.Stderr, "api: unknown command %q\n\nusage: api            run the server\n       api migrate    apply database migrations (api migrate -h)\n", os.Args[1])
			os.Exit(2)
		}
		os.Exit(runMigrate(os.Args[2:], os.Stdout, os.Stderr))
	}

	if err := loadConfigFile(); err != nil {
		slog.Error("load config file", "error", err)
		os.Exit(1)
	}
	cfg := mustLoadConfig()
	setupLogger(cfg.AppEnv)

	slog.Info("starting", "env", cfg.AppEnv, "port", cfg.Port, "web_base_url", cfg.WebBaseURL, "allowed_origins", cfg.AllowedOrigins())

	// ── Database ──────────────────────────────────────────────────────────────
	if cfg.DBMinConns > cfg.DBMaxConns {
		slog.Error("DB_MIN_CONNS must not exceed DB_MAX_CONNS",
			"min", cfg.DBMinConns, "max", cfg.DBMaxConns)
		os.Exit(1)
	}

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		slog.Error("parse database url", "error", err)
		os.Exit(1)
	}
	poolCfg.MaxConns = int32(cfg.DBMaxConns)
	poolCfg.MinConns = int32(cfg.DBMinConns)
	poolCfg.MaxConnLifetime = time.Hour
	poolCfg.MaxConnIdleTime = 10 * time.Minute
	poolCfg.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(context.Background(), poolCfg)
	if err != nil {
		slog.Error("connect to database", "error", err)
		os.Exit(1)
	}

	queries := db.New(pool)

	// ── Email ─────────────────────────────────────────────────────────────────
	mailer := email.NewSMTPMailer(
		cfg.SMTPHost, cfg.SMTPPort,
		cfg.SMTPUsername, cfg.SMTPPassword,
		cfg.SMTPFromEmail, cfg.SMTPFromName,
	)

	// ── Services ──────────────────────────────────────────────────────────────
	authSvc := app.NewAuthService(queries, pool, mailer, app.AuthServiceConfig{
		JWTSecret:      cfg.JWTSecret,
		AccessExpiry:   cfg.JWTAccessExpiry,
		RefreshExpiry:  cfg.RefreshTokenExpiry,
		BCryptCost:     cfg.BCryptCost,
		PasswordMinLen: cfg.PasswordMinLen,
		AppBaseURL:     cfg.WebBaseURL,
		AppName:        cfg.SMTPFromName,
	})
	userSvc := app.NewUserService(queries)
	friendSvc := app.NewFriendService(queries, pool, app.FriendServiceConfig{Cooldown: 10 * 24 * time.Hour})
	leaderboardSvc := app.NewLeaderboardService(queries, friendSvc, app.LeaderboardServiceConfig{})
	roomSvc := app.NewRoomService(queries, pool)
	valkeyClient := redis.NewClient(&redis.Options{Addr: cfg.ValkeyAddr})
	defer func() { _ = valkeyClient.Close() }()
	broadcaster := realtime.NewValkeyBroadcaster(valkeyClient)
	quickMatchSvc := app.NewQuickMatchService(queries, pool, roomSvc, app.QuickMatchServiceConfig{})

	// Concept2 Logbook is optional: without CONCEPT2_CLIENT_ID and
	// CONCEPT2_CLIENT_SECRET both stay nil and the router hides it.
	var (
		concept2Svc    *app.Concept2Service
		concept2Client *concept2.Client
	)
	if cfg.Concept2Enabled() {
		concept2Client = concept2.New(cfg.Concept2BaseURL, cfg.Concept2ClientID, cfg.Concept2ClientSecret, cfg.Concept2RedirectURL())
		concept2Svc = app.NewConcept2Service(queries, app.Concept2ServiceConfig{
			Sealer: concept2.NewSealer([]byte(cfg.JWTSecret)),
			Client: concept2Client,
		})
		slog.Info("concept2 logbook enabled", "base_url", cfg.Concept2BaseURL)
	}
	raceCfg := app.RaceServiceConfig{}
	if concept2Svc != nil {
		// Set only when enabled: a nil *Concept2Service in the interface
		// would not be a nil ResultPoster.
		raceCfg.ResultPoster = concept2Svc
	}
	raceSvc := app.NewRaceService(queries, pool, broadcaster, raceCfg)

	// ── Background context (token cleanup + rate-limiter sweepers) ────────────
	// cleanupCtx is cancelled after the HTTP server drains, giving background
	// goroutines a clean signal to stop without racing active requests.
	cleanupCtx, stopCleanup := context.WithCancel(context.Background())

	// ── Router ────────────────────────────────────────────────────────────────
	handler := internalhttp.NewRouter(cleanupCtx, internalhttp.RouterConfig{
		Queries:           queries,
		Pool:              pool,
		AuthSvc:           authSvc,
		UserSvc:           userSvc,
		RoomSvc:           roomSvc,
		RaceSvc:           raceSvc,
		Broadcaster:       broadcaster,
		QuickMatchSvc:     quickMatchSvc,
		FriendSvc:         friendSvc,
		LeaderboardSvc:    leaderboardSvc,
		Concept2Svc:       concept2Svc,
		Concept2Client:    concept2Client,
		JWTSecret:         cfg.JWTSecret,
		WebBaseURL:        cfg.WebBaseURL,
		AllowedOrigins:    cfg.AllowedOrigins(),
		Secure:            cfg.AppEnv == "production",
		DevMode:           devModeForAppEnv(cfg.AppEnv),
		TrustedProxyCount: cfg.TrustedProxyCount,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// ── Token cleanup background worker ───────────────────────────────────────
	go app.RunTokenCleanup(cleanupCtx, queries)

	// ── Resume races a previous run left unfinished ───────────────────────────
	if err := handler.ResumeRaces(); err != nil {
		slog.Error("resume unfinished races", "error", err)
	}

	// ── Concept2 result poster ──────────────────────────────────────────────
	// Posts queued results, including those a previous run left pending.
	posterDone := make(chan struct{})
	if concept2Svc != nil {
		go func() {
			defer close(posterDone)
			_ = concept2Svc.RunPoster(cleanupCtx, concept2PostInterval)
		}()
	} else {
		close(posterDone)
	}

	// ── Graceful shutdown ─────────────────────────────────────────────────────
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("listening", "addr", srv.Addr)
		if listenErr := srv.ListenAndServe(); listenErr != nil && !errors.Is(listenErr, http.ErrServerClosed) {
			slog.Error("listen", "error", listenErr)
			os.Exit(1)
		}
	}()

	<-sigCtx.Done()
	slog.Info("shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown", "error", err)
	}

	// Stop background goroutines (token cleanup, rate-limiter sweepers,
	// Concept2 poster).
	stopCleanup()
	select {
	case <-posterDone:
	case <-shutdownCtx.Done():
		slog.Error("concept2 poster stop timed out", "error", shutdownCtx.Err())
	}

	// Wait for in-flight race begins to finish or reset their rooms.
	waitDone := make(chan struct{})
	go func() {
		handler.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-shutdownCtx.Done():
		slog.Error("in-flight race begins wait timed out", "error", shutdownCtx.Err())
	}

	// Wait for any in-flight email deliveries to complete before closing the pool.
	authSvc.Shutdown()

	pool.Close()
	slog.Info("shutdown complete")
}

// ── Config ────────────────────────────────────────────────────────────────────

type config struct {
	AppEnv string
	Port   string
	// WebBaseURL is the web app's public URL: emailed links, join links and
	// the end of the Concept2 connect flow point there.
	WebBaseURL string
	// APIBaseURL is this API's public URL, as browsers reach it. The
	// Concept2 OAuth callback is registered under it.
	APIBaseURL string
	// CORSAllowedOrigins are browser origins allowed to call the API besides
	// WebBaseURL's own.
	CORSAllowedOrigins   []string
	DatabaseURL          string
	ValkeyAddr           string
	DBMaxConns           int
	DBMinConns           int
	TrustedProxyCount    int
	JWTSecret            string
	JWTAccessExpiry      time.Duration
	RefreshTokenExpiry   time.Duration
	BCryptCost           int
	PasswordMinLen       int
	SMTPHost             string
	SMTPPort             string
	SMTPUsername         string
	SMTPPassword         string
	SMTPFromEmail        string
	SMTPFromName         string
	Concept2ClientID     string
	Concept2ClientSecret string
	Concept2BaseURL      string
}

func (c config) Concept2Enabled() bool {
	return c.Concept2ClientID != "" && c.Concept2ClientSecret != ""
}

func (c config) Concept2RedirectURL() string {
	return c.APIBaseURL + "/me/concept2/callback"
}

// AllowedOrigins are the browser origins whose pages may call the API with
// the user's session: the web app's, then any extras.
func (c config) AllowedOrigins() []string {
	return append([]string{c.WebBaseURL}, c.CORSAllowedOrigins...)
}

// defaultPort is the API's listening port when PORT is not set.
const defaultPort = "8081"

// defaultConfigFile is the dotenv file read when CONFIG_FILE is not set.
const defaultConfigFile = ".env"

// loadConfigFile reads the dotenv config file into the process environment.
// CONFIG_FILE names the file, which must then exist; unset or empty, ./.env is
// read if it is there. Variables already set in the environment win over the
// file, so a single value can still be overridden at launch.
func loadConfigFile() error {
	path := os.Getenv("CONFIG_FILE")
	if path == "" {
		if _, err := os.Stat(defaultConfigFile); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		path = defaultConfigFile
	}
	if err := godotenv.Load(path); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

func mustLoadConfig() config {
	cfg := config{
		AppEnv:               getEnvOrDefault("APP_ENV", "development"),
		Port:                 getEnvOrDefault("PORT", defaultPort),
		WebBaseURL:           strings.TrimRight(mustGetEnv("WEB_BASE_URL"), "/"),
		DatabaseURL:          mustGetEnv("DATABASE_URL"),
		ValkeyAddr:           getEnvOrDefault("VALKEY_ADDR", "localhost:6379"),
		JWTSecret:            mustGetEnv("JWT_SECRET"),
		SMTPHost:             mustGetEnv("SMTP_HOST"),
		SMTPPort:             mustGetEnv("SMTP_PORT"),
		SMTPUsername:         os.Getenv("SMTP_USERNAME"),
		SMTPPassword:         os.Getenv("SMTP_PASSWORD"),
		SMTPFromEmail:        mustGetEnv("SMTP_FROM_EMAIL"),
		SMTPFromName:         getEnvOrDefault("SMTP_FROM_NAME", "App"),
		Concept2ClientID:     os.Getenv("CONCEPT2_CLIENT_ID"),
		Concept2ClientSecret: os.Getenv("CONCEPT2_CLIENT_SECRET"),
		Concept2BaseURL:      getEnvOrDefault("CONCEPT2_BASE_URL", "https://log-dev.concept2.com"),
	}

	cfg.APIBaseURL = strings.TrimRight(getEnvOrDefault("API_BASE_URL", "http://localhost:"+cfg.Port), "/")
	for _, o := range strings.Split(os.Getenv("CORS_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			cfg.CORSAllowedOrigins = append(cfg.CORSAllowedOrigins, o)
		}
	}

	if len(cfg.JWTSecret) < 32 {
		slog.Error("JWT_SECRET must be at least 32 bytes")
		os.Exit(1)
	}

	var err error
	cfg.DBMaxConns, err = strconv.Atoi(getEnvOrDefault("DB_MAX_CONNS", "25"))
	if err != nil {
		cfg.DBMaxConns = 25
	}

	cfg.DBMinConns, err = strconv.Atoi(getEnvOrDefault("DB_MIN_CONNS", "5"))
	if err != nil {
		cfg.DBMinConns = 5
	}

	cfg.TrustedProxyCount, err = strconv.Atoi(getEnvOrDefault("TRUSTED_PROXY_COUNT", "0"))
	if err != nil {
		cfg.TrustedProxyCount = 0
	}

	cfg.JWTAccessExpiry, err = time.ParseDuration(getEnvOrDefault("JWT_ACCESS_EXPIRY", "15m"))
	if err != nil {
		cfg.JWTAccessExpiry = 15 * time.Minute
	}

	// REFRESH_TOKEN_EXPIRY is the session's idle lifetime: each refresh slides
	// the expiry forward, so only a session unused this long has to log in again.
	cfg.RefreshTokenExpiry, err = time.ParseDuration(getEnvOrDefault("REFRESH_TOKEN_EXPIRY", "240h"))
	if err != nil {
		cfg.RefreshTokenExpiry = 240 * time.Hour
	}

	cfg.BCryptCost, err = strconv.Atoi(getEnvOrDefault("BCRYPT_COST", "12"))
	if err != nil {
		cfg.BCryptCost = 12
	}

	cfg.PasswordMinLen, err = strconv.Atoi(getEnvOrDefault("PASSWORD_MIN_LENGTH", "8"))
	if err != nil {
		cfg.PasswordMinLen = 8
	}

	return cfg
}

func mustGetEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		slog.Error(fmt.Sprintf("required environment variable %s is not set", key))
		os.Exit(1)
	}
	return v
}

func getEnvOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// concept2PostInterval is how often the Concept2 poster looks for due posts.
const concept2PostInterval = 30 * time.Second

// devModeForAppEnv is the single owner of DevMode: every environment except
// production is DevMode. It drives dev-only routes and UI only.
func devModeForAppEnv(appEnv string) bool {
	return appEnv != "production"
}

func setupLogger(env string) {
	var handler slog.Handler
	if env == "production" {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	} else {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	}
	slog.SetDefault(slog.New(handler))
}

// Compile-time checks.
var _ handlers.DBPinger = (*pgxpool.Pool)(nil)
var _ db.DBTX = (*pgxpool.Pool)(nil)
