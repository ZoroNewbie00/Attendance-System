# ============================================================
# AttendSync Backend — Multi-stage Docker Build
# ============================================================

# ── Stage 1: Build ───────────────────────────────────────────
FROM golang:1.23-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /build

# Cache dependencies
COPY apps/backend/go.mod apps/backend/go.sum* ./
RUN go mod download

# Copy source
COPY apps/backend/ .

# Build static binary
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-w -s" -o /attendsync-server ./cmd/server

# ── Stage 2: Run ────────────────────────────────────────────
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

# Non-root user for security
RUN adduser -D -g '' appuser
USER appuser

WORKDIR /app

COPY --from=builder /attendsync-server .

EXPOSE 8080 8081

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8081/healthz || exit 1

ENTRYPOINT ["./attendsync-server"]
