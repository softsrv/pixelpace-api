# pixelpace-api

The back end of [PixelPace](https://pixelpace.app), a web app for racing other rowers in real time on Concept2 rowing machines. It is a JSON HTTP and WebSocket API: accounts and sessions, rooms and quick match, live race telemetry, friends, leaderboards and the Concept2 Logbook integration. It serves no pages; the browser UI is [pixelpace-web](https://github.com/softsrv/pixelpace-web).

## Running it

The quickest way to run the whole application is the compose stack in [pixelpace-tools](https://github.com/softsrv/pixelpace-tools), checked out next to this repository:

```sh
docker compose -f ../pixelpace-tools/compose.development.yaml up --build
```

That builds `Dockerfile.dev` and runs this API under [air](https://github.com/air-verse/air) with this source tree mounted, so saving a `.go` or `.sql` file rebuilds and restarts it. It listens on http://localhost:8081, next to the pages on http://localhost:8080 and smtp4dev's inbox on http://localhost:5000. Its settings come from `pixelpace-tools/.env.development`; see that repository's README.

To run the API on its own you need Postgres 17 and Valkey, with the migrations in `db/migrations` applied, and an SMTP server:

```sh
cp .env.example .env     # then fill in JWT_SECRET and anything else that differs
make migrate-up          # go run ./cmd/api migrate up
make run                 # listens on PORT (default 8081)
```

`GET /health` reports liveness and `GET /ready` checks the database.

### Migrations

The binary carries the migrations in `db/migrations` (embedded at build time) and applies them itself. The server never migrates on startup; that is a separate one-shot step, so a failed migration stops there rather than crash-looping the API:

```sh
api migrate up          # apply every pending migration (the stacks run this before the API)
api migrate down [N]    # roll back N migrations (default 1)
api migrate version     # current version; exits 1 if a migration failed half-way (dirty)
api migrate force V     # after fixing a failed migration by hand, record version V
```

It needs only `DATABASE_URL`, read the same way as the server's settings. Two runs started together are safe: Postgres's advisory lock lets one apply each migration. In the image the binary is `./api` and the entrypoint, so `docker run … trriplejay/pixelpace-api migrate up` works. Locally, `make migrate-up`, `migrate-down` and `migrate-status` run it with `go run`.

## Configuration

The API reads a dotenv file at startup (via [godotenv](https://github.com/joho/godotenv)):

- `CONFIG_FILE` names the file. When it is set, the file must exist, or the API exits at startup.
- With `CONFIG_FILE` unset or empty, the API reads `./.env` if there is one.
- Variables already set in the environment win over the file.
- The image sets `CONFIG_FILE=/config/.env` and expects the file mounted there: `docker run -v "$PWD/.env":/config/.env:ro -p 8081:8081 …` (`make docker-run` does this). The image runs as uid 65532, so on Linux the file must be readable by that user. Set `CONFIG_FILE` to an empty string to configure the container with environment variables alone.

The API exits at startup if any of these is missing or empty: `WEB_BASE_URL`, `DATABASE_URL`, `JWT_SECRET` (at least 32 bytes), `SMTP_HOST`, `SMTP_PORT`, `SMTP_FROM_EMAIL`. `JWT_SECRET` also derives the encryption key for Concept2 OAuth tokens at rest, so rotating it forces every Concept2 connection to reconnect.

| Variable | Default | Purpose |
|---|---|---|
| `PORT` | `8081` | Listening port |
| `WEB_BASE_URL` | (required) | The web app's public URL. Emailed links, join links and the end of the Concept2 connect flow point here, and its origin may call the API. |
| `API_BASE_URL` | `http://localhost:$PORT` | This API's public URL as browsers reach it. The Concept2 OAuth callback is `<API_BASE_URL>/me/concept2/callback`; register that with Concept2. |
| `CORS_ALLOWED_ORIGINS` | (none) | Comma-separated extra browser origins allowed to call the API with the user's session |
| `TRUSTED_PROXY_COUNT` | `0` | Reverse proxies in front of the API, for client IPs in rate limiting |
| `CONCEPT2_CLIENT_ID`, `CONCEPT2_CLIENT_SECRET` | (none) | Enable the Concept2 integration when both are set |
| `CONCEPT2_BASE_URL` | `https://log-dev.concept2.com` | Switch to `https://log.concept2.com` after Concept2 approves the client |

See [.env.example](.env.example) for the rest.

### Browsers and cookies

The web app's pages call this API from the browser with `credentials: 'include'`. Sessions are httpOnly `SameSite=Lax` cookies set by the API, so the web app and the API must be on the same site: `localhost:8080` and `localhost:8081` in development, `pixelpace.app` and `api.pixelpace.app` in production. Only the origins above may send credentialed requests; state-changing requests from any other origin are refused.

## Development

```sh
make test               # unit tests
make test-integration   # integration tests in throwaway Postgres and Valkey containers
make fmt lint
```

See [CLAUDE.md](CLAUDE.md) for the architecture, the auth design and the full command list, and [docs/architecture.md](docs/architecture.md) for the race lifecycle and telemetry.

On pushes to `main` that pass CI, GitHub Actions publishes `trriplejay/pixelpace-api` to Docker Hub with `latest` and `sha-<short>` tags.
