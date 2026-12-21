# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

pixelpace-api is PixelPace's back end: a JSON HTTP and WebSocket API. It serves no pages. The browser UI is [pixelpace-web](https://github.com/softsrv/pixelpace-web), which calls this API directly from the browser. [pixelpace-tools](https://github.com/softsrv/pixelpace-tools) holds the compose stack (web, API, Postgres, Valkey) and the deployment. Locally the three repositories are checked out side by side.

## Commands

```bash
docker compose -f ../pixelpace-tools/compose.development.yaml up --build  # Whole stack; this API runs air (Dockerfile.dev, .air.toml) on the mounted source
docker compose -f ../pixelpace-tools/compose.development.yaml logs -f api # Follow the API container's output
docker compose -f ../pixelpace-tools/compose.development.yaml down        # Stop the stack (add -v to wipe the dev database)
make run              # Run on the host (reads ./.env; see .env.example)
make build            # Compile to ./bin/pixelpace-api
make test             # Run unit tests
make test-integration # Run integration tests (starts disposable Postgres and Valkey containers via Docker, applies migrations, and runs integration-tagged tests one package at a time with -p 1; fails if any test skips or none runs; needs Docker and GNU `timeout` — on macOS `gtimeout` from coreutils)
make test-cover       # Run tests with HTML coverage report
make fmt              # gofmt the repo
make lint             # golangci-lint run

# Database
make migrate-up                   # Apply pending migrations (go run ./cmd/api migrate up)
make migrate-down                 # Roll back last migration (migrate down 1)
make migrate-create NAME=<name>   # Create the next NNNNNN_<name>.up/.down.sql pair
make migrate-status               # Show current migration version (migrate version)
make sqlc-generate                # Regenerate internal/db/ from db/queries/
make sqlc-install                 # Install the pinned sqlc (SQLC_VERSION in Makefile)
make sqlc-check                   # Verify internal/db/ matches what sqlc generates (CI fails when internal/db is stale); fails if sqlc is not the pinned version

# Docker
make docker-build     # Build the image
make docker-run       # Run it with ./.env mounted at /config/.env
make prod             # Build the production image (multi-stage, distroless, non-root)
```

Merges into `main` require a pull request with `ci` green. Run `make fmt lint test test-integration` before opening a PR; see [docs/merge-gate.md](docs/merge-gate.md) for details on the merge gate. CI also fails a pull request that changes more counted files or lines than the bound in `.github/pr-size.json`; check your branch locally with `go run ./cmd/prsize -base $(git merge-base origin/main HEAD) -head HEAD`.

To run a single Go test:
```bash
go test ./internal/auth/... -run TestJWTRoundTrip
./scripts/test-integration.sh -run TestMigration000020ReversibleIntegration  # same throwaway containers as make test-integration; extra args go to go test, and a filter matching no test fails the run
TEST_DATABASE_URL=... VALKEY_ADDR=... go test -tags integration ./internal/app/... -run TestMigration000020ReversibleIntegration  # against services you run yourself; without TEST_DATABASE_URL (and VALKEY_ADDR where used) the test skips
```

## Architecture

`cmd/api/main.go` is bootstrap-only: config parsing, DB pool construction, dependency wiring, HTTP server start, and graceful shutdown (SIGINT/SIGTERM → 30s drain → pool close). No business logic lives here.

### Layer flow

```
HTTP handlers (internal/http/handlers/)   ← JSON in, JSON out
    ↓
Service layer (internal/app/)          ← business logic + orchestration
    ↓
DB layer (internal/db/)                ← sqlc-generated, pgx/v5 driver
    ↑
Middleware (internal/http/middleware/)  ← auth, CORS, rate limiting, security headers, body limit, logging, request ID
```

### Key packages

| Package | Purpose |
|---|---|
| `cmd/api` | Bootstrap: configuration, dependency wiring, background workers, HTTP startup and shutdown; the `migrate` subcommand (`migrate.go`) |
| `db` | `embed.go` embeds `db/migrations` into the binary (`db.Migrations`); also holds `queries/` and the sqlc config |
| `cmd/coursegen` | Dev tool: generate a course as JSON, or a PNG preview drawn with `../pixelpace-art/dist` (`go run ./cmd/coursegen -seed 42 -length 1000 -lanes 4 -png course.png`) |
| `cmd/prsize` | CI pull-request size guard: counts changed files and lines against the bound in `.github/pr-size.json` and exits 1 past it |
| `internal/app` | `AuthService`, `UserService`, `RoomService`, `RaceService`, `QuickMatchService`, `FriendService`, `LeaderboardService`, `Concept2Service`, and `RunTokenCleanup` |
| `internal/auth` | JWT issue/validate, token hashing (SHA-256), refresh/reset/verification token generation |
| `internal/course` | Deterministic race-course generator: seed + length, lanes, season, biome → river, villages, farms, bridges as tile layers, sprites and anchors. Not yet wired to races. See `doc.go` and, to add art, `catalog.go` |
| `internal/concept2` | Concept2 Logbook OAuth and API client; AES-GCM token sealing |
| `internal/db` | sqlc-generated repository code; never edit by hand — regenerate with `make sqlc-generate` |
| `internal/email` | `Mailer` interface, `SMTPMailer`, `NoopMailer` for tests, and email templates |
| `internal/http` | Route registration, CORS and cross-origin protection, and middleware wiring in `router.go` |
| `internal/http/handlers` | JSON handlers: auth and sessions, `/me`, rooms and lobby, quick match, race view and WebSocket, friends, leaderboard, and Concept2 |
| `internal/http/middleware` | Authentication, CORS, rate limiting, security headers, body limits, request logging, and request IDs |
| `internal/realtime` | `Broadcaster` interface, Valkey pub/sub on `race:<id>`, and an in-memory `Fake` for tests |
| `internal/users` | Email normalization and validation, password validation |

### Product core

- **Rooms and quick match:** `RoomService` manages the lobby, membership, guest readiness and the host's start action. `QuickMatchService` handles quick match. See the room and quick-match routes in [`router.go`](internal/http/router.go).
- **Races and realtime:** `RaceService` coordinates equipment readiness, race start, sample storage and settlement. `GET /races/{id}/ws` takes telemetry from authenticated participants and streams race events. At startup [`main.go`](cmd/api/main.go) wires the Valkey broadcaster (`VALKEY_ADDR` defaults to `localhost:6379`) so events can reach racers connected to other API instances.
- **Concept2:** `Concept2Service` manages the Logbook connection and posting; see the `/me/concept2*` routes in [`router.go`](internal/http/router.go). Connect and callback are browser navigations: the callback lands on this API and redirects to the web app's `/profile`. Bootstrap starts `RunPoster` when Concept2 is configured and always starts `RunTokenCleanup` (at startup and then daily at 03:00).

See [Race architecture](docs/architecture.md) for the room and race lifecycle, telemetry and reconnect, and Concept2 result posting.

### HTTP API conventions

- **JSON only.** Request bodies must be `application/json` (anything else gets 415); an empty body decodes to zero values. Responses are JSON; errors are `{"error": "<code>", "message": "<text for the player>"}`. Messages never carry wrapped internal errors.
- **No redirects to pages.** An unauthenticated request gets 401 `unauthenticated`, an unverified user 403 `email_not_verified`; the web app decides where to send the player. The only redirects are the Concept2 connect and callback navigations.
- **Browser origins.** The web app calls the API from another origin. `middleware.CORS` lets the configured origins (`WEB_BASE_URL` plus `CORS_ALLOWED_ORIGINS`) send credentials and read responses, and answers their preflights. `http.CrossOriginProtection` refuses state-changing requests from any other origin, and the WebSocket upgrade accepts only those origins.

### Auth design

- **Access tokens**: JWT (HS256), 15-minute lifetime, delivered as `access_token` httpOnly cookie and in response body.
- **Refresh tokens**: 32-byte random, SHA-256 hashed before DB storage, `refresh_token` httpOnly cookie at `Path=/`. **Sliding 10-day idle lifetime** (`REFRESH_TOKEN_EXPIRY`, default `240h`): each refresh moves `expires_at` to that long from now, so an active session never expires and one unused for 10 days must log in again. **No rotation** — `Refresh` issues a new access token and reuses the same refresh token, updating `last_used_at`, device metadata and `expires_at` in place.
- **Session refresh is server-side**: `middleware.Authenticate` (built with `WithSessionRefresh(authH)`) renews a missing, expired or invalid access token from the refresh cookie on the request itself via `AuthHandler.RefreshSession`, sets fresh cookies, and lets the request through; only a dead session gets 401. `POST /auth/refresh` remains for API clients.
- **A new login replaces the browser's old session**: `Login` and the `VerifyEmail` auto-login revoke every `refresh_token` cookie the request presents (`DeviceMeta.ReplacesRefreshTokens`) once the new session is issued, so re-logging in from the same browser doesn't pile up rows in the session list. A login from another device presents none and leaves other sessions alone.
- **Cookies**: `SameSite=Lax`, httpOnly, `Secure` in production, host-only on the API's host. The web app and the API must be same-site (for example `pixelpace.app` and `api.pixelpace.app`, or `localhost:8080` and `localhost:8081`) so the browser sends the cookies on the web app's `fetch(..., {credentials: 'include'})` calls. No CSRF tokens — CSRF is mitigated by SameSite=Lax, JSON-only bodies (which need a CORS preflight cross-origin), and cross-origin protection.
- **Email verification**: link-based. A 32-byte token (SHA-256 hashed in DB, 24h lifetime) is emailed as a link to the web app's `/verify-email?token=` page, which redeems it with `POST /auth/verify-email`; that marks the email verified and logs the user in.
- **Login timing**: when the email is unknown, `Login` still runs a bcrypt comparison against a precomputed dummy hash so response latency doesn't reveal which emails are registered.
- **Account locking**: 10 failed login attempts → `locked_until = NOW() + 1h`.
- **Token cleanup**: background goroutine fires daily at 03:00; purges expired/revoked tokens per retention policy.

### Middleware chain (outermost → innermost)

```
RequestID → Logging → SecurityHeaders → CORS → CrossOriginProtection → BodyLimit → mux
```

`BodyLimit` caps request bodies at 1 MiB (`DefaultMaxBodyBytes`) via `http.MaxBytesReader`. Auth middleware (`middleware.Authenticate`) is applied per-route, not globally.

### Rate limiting

In-memory (`sync.Map`), not shared across instances. Key functions: `IPKeyFunc`, `CookieRefreshTokenKeyFunc`, `JSONEmailKeyFunc`. Limits: login 5/15min, register 3/hr, refresh 10/min, forgot-password 3/hr, reset-password 5/hr, verify-email 10/hr.

## Database

Migrations in `db/migrations/` (golang-migrate format). `db/embed.go` embeds them into the binary, and `api migrate up|down [N]|version|force V` (`cmd/api/migrate.go`, golang-migrate as a library over pgx/v5) applies them to `DATABASE_URL`. The tools stacks run `migrate up` from the same image as a one-shot service before the API starts; the server itself never migrates on startup. `TestEmbeddedMigrationsMatchDisk` fails if the embed misses a file. SQL queries in `db/queries/` — edit these, then run `make sqlc-generate` to regenerate `internal/db/`.

pgxpool config: max 25 conns (`DB_MAX_CONNS`), min 5, max lifetime 1h, idle timeout 10min, health check 1min.

## Environment

Copy `.env.example` to `.env`. The API loads it itself at startup with godotenv (`loadConfigFile` in `cmd/api/main.go`): `CONFIG_FILE` names the file (it must then exist), else `./.env` is read if present; variables already in the environment override the file. The image sets `CONFIG_FILE=/config/.env`. Required vars: `DATABASE_URL`, `JWT_SECRET` (≥32 bytes), `WEB_BASE_URL`, and the `SMTP_HOST`, `SMTP_PORT` and `SMTP_FROM_EMAIL` vars. `PORT` (default `8081`) is the listening port; `API_BASE_URL` (default `http://localhost:$PORT`) is the API's public URL, under which the Concept2 callback is registered; `CORS_ALLOWED_ORIGINS` adds browser origins beyond `WEB_BASE_URL`'s. `APP_ENV=production` gates JSON logging, secure cookies, and suppresses debug error detail.

## Tech constraints

- Go stdlib first; propose libraries with rationale before adding.
- `html/template` only (not `text/template`) for any HTML, such as email bodies — auto-escaping prevents XSS.
- The API serves JSON and WebSockets only; pages and assets belong to pixelpace-web.
- Parameterized SQL only (sqlc enforces this).
- bcrypt cost factor 12; passwords capped at 72 bytes (bcrypt's input limit) in `users.ValidatePassword`.
- UUIDv7 via `github.com/google/uuid`.

## Deploy and consumers

On pushes to `main` that pass CI, GitHub Actions publishes `trriplejay/pixelpace-api` to Docker Hub with `latest` and `sha-<short>` tags. pixelpace-tools' `compose.production.yaml` runs it behind Caddy at `API_BASE_URL`, and runs the same image as `api migrate up` before the server on every `up`.

## Agent skills

### Issue tracker

Issues live as GitHub issues in `softsrv/pixelpace-api` (via `gh` CLI). See `docs/agents/issue-tracker.md`.

### Domain docs

Single-context: root `CONTEXT.md` + `docs/adr/`. See `docs/agents/domain.md`.
