# ── Stage 1: Builder ─────────────────────────────────────────────────────────
FROM golang:1.27.2-alpine AS builder

WORKDIR /build

# Download dependencies first (layer cache)
COPY go.mod go.sum ./
RUN go mod download

# Compile Go binary
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build \
      -ldflags="-s -w" \
      -o /build/bin/api \
      ./cmd/api

# ── Stage 2: Runtime ─────────────────────────────────────────────────────────
FROM gcr.io/distroless/static:latest

WORKDIR /app

# Create non-root user
# (distroless has uid 65532 as "nonroot"; we use that)
USER 65532:65532

# Copy compiled binary. The API serves JSON only: no templates or static files.
COPY --from=builder --chown=65532:65532 /build/bin/api ./api

# The API reads its settings from a dotenv file, expected mounted read-only at
# this path (it must be readable by uid 65532). Point CONFIG_FILE elsewhere to
# move it, or set it empty to rely on environment variables alone. Variables
# set in the environment override the file.
ENV CONFIG_FILE=/config/.env
ENV PORT=8081

EXPOSE 8081

ENTRYPOINT ["./api"]
