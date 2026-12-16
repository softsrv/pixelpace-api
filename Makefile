APP_NAME         := pixelpace-api
BIN_DIR          := ./bin
MODULE           := github.com/softsrv/pixelpace-api
# The one owner of the sqlc version: CI installs it via `make sqlc-install`,
# and sqlc-check refuses any other version (it is recorded in the headers of
# the generated files under internal/db).
SQLC_VERSION     := v1.31.1
# Where `make sqlc-install` puts sqlc (go install: GOBIN, else the first GOPATH
# entry's bin). The sqlc targets run that binary when it exists, so they work
# without GOPATH/bin on PATH (as in CI); otherwise they use `sqlc` on PATH.
SQLC_INSTALL_DIR  = $(or $(shell go env GOBIN),$(firstword $(subst :, ,$(shell go env GOPATH)))/bin)
SQLC              = $(if $(wildcard $(SQLC_INSTALL_DIR)/sqlc),$(SQLC_INSTALL_DIR)/sqlc,sqlc)

# Load .env if present (for local dev convenience)
-include .env
export
# Make-only: keep the bare `export` above from running `go env` for every recipe.
unexport SQLC_INSTALL_DIR SQLC

.PHONY: air run build test test-integration test-cover fmt lint \
        migrate-up migrate-down migrate-create migrate-status \
        sqlc-install sqlc-generate sqlc-check \
        docker-build docker-run prod clean

## ── Development ─────────────────────────────────────────────────────────────

# The whole application stack (web, this API, Postgres, Valkey, smtp4dev and a
# one-shot migrate) lives in pixelpace-tools, checked out next to this repo:
#   docker compose -f ../pixelpace-tools/compose.development.yaml up --build
# runs this API under air against this source tree. The targets below run it
# on the host instead.

air:
	air

run:
	go run ./cmd/api

build:
	go build -ldflags="-s -w" -o $(BIN_DIR)/$(APP_NAME) ./cmd/api

## ── Quality ──────────────────────────────────────────────────────────────────

test:
	go test ./...

test-integration:
	./scripts/test-integration.sh

test-cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

fmt:
	gofmt -w .

lint:
	golangci-lint run

## ── Database ─────────────────────────────────────────────────────────────────

# The API binary applies its own migrations (`api migrate`, cmd/api/migrate.go,
# from the files embedded from db/migrations) against DATABASE_URL.
migrate-up:
	go run ./cmd/api migrate up

migrate-down:
	go run ./cmd/api migrate down 1

migrate-status:
	go run ./cmd/api migrate version

# The next NNNNNN_<name>.up.sql / .down.sql pair in db/migrations.
migrate-create:
	@test -n "$(NAME)" || (echo "Usage: make migrate-create NAME=<name>" && exit 1)
	@last=$$(ls db/migrations/*.up.sql | sed 's|.*/||; s|_.*||' | sort -n | tail -1); \
	  next=$$(printf '%06d' $$(expr $$last + 1)); \
	  for d in up down; do f=db/migrations/$${next}_$(NAME).$$d.sql; touch $$f; echo $$f; done

sqlc-generate:
	$(SQLC) generate -f db/sqlc.yaml

sqlc-install:
	go install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)

# Fails when sqlc is missing or not $(SQLC_VERSION), when git fails, or when
# regenerating changes or adds any file under internal/db.
sqlc-check:
	@command -v $(SQLC) >/dev/null 2>&1 || { \
		echo "sqlc not found in $(SQLC_INSTALL_DIR) or on PATH: run 'make sqlc-install' (installs sqlc $(SQLC_VERSION))" >&2; \
		exit 1; \
	}
	@v=$$($(SQLC) version) || { echo "sqlc-check: 'sqlc version' failed" >&2; exit 1; }; \
	if [ "$$v" != "$(SQLC_VERSION)" ]; then \
		echo "sqlc $$v found, but internal/db is generated with $(SQLC_VERSION): run 'make sqlc-install'" >&2; \
		exit 1; \
	fi
	@$(MAKE) --no-print-directory sqlc-generate
	@out=$$(git status --porcelain -- internal/db) || { echo "sqlc-check: git status failed" >&2; exit 1; }; \
	if [ -n "$$out" ]; then \
		echo "internal/db is stale; run 'make sqlc-generate' and commit:" >&2; \
		echo "$$out"; \
		git diff -- internal/db; \
		exit 1; \
	fi

## ── Docker ───────────────────────────────────────────────────────────────────

docker-build:
	docker build -t $(APP_NAME):dev .

docker-run:
	docker run --rm -d \
	  -v "$(CURDIR)/.env":/config/.env:ro \
	  -p $(or $(PORT),8081):$(or $(PORT),8081) \
	  $(APP_NAME):dev

prod:
	docker build -t $(APP_NAME):prod --build-arg APP_ENV=production .

## ── Clean ────────────────────────────────────────────────────────────────────

clean:
	rm -rf $(BIN_DIR) tmp/
