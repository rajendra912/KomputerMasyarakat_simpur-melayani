# Stage 1: Build binary statis (pure-Go SQLite, tanpa CGO)
FROM golang:alpine AS builder

WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/simpur-melayani ./cmd/server

# Stage 2: Runtime Alpine minimal dengan non-root user
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -S appgroup \
    && adduser -S appuser -G appgroup \
    && mkdir -p /data/uploads \
    && chown -R appuser:appgroup /data

WORKDIR /app
COPY --from=builder /out/simpur-melayani /app/simpur-melayani

ENV PORT=8080 \
    DB_PATH=/data/simpur.db \
    UPLOAD_DIR=/data/uploads \
    DEMO_MODE=true \
    SECURE_COOKIE=false \
    SESSION_TTL_HOURS=24 \
    MAX_UPLOAD_MB=5 \
    TZ=Asia/Jakarta

USER appuser
EXPOSE 8080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/app/simpur-melayani"]
