# syntax=docker/dockerfile:1

# ==============================================================================
# Stage 1: Build Angular 21 + PrimeNG 21 Workflow Designer UI
# ==============================================================================
FROM --platform=$BUILDPLATFORM node:22-alpine AS ui-builder

WORKDIR /src/examples/ui

COPY examples/ui/package.json examples/ui/package-lock.json ./
RUN npm ci

COPY examples/ui/ ./
ENV CI=true NG_CLI_ANALYTICS=false
RUN npm run build

# ==============================================================================
# Stage 2: Build Go Workflow Server Binary
# ==============================================================================
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS go-builder

ENV GOTOOLCHAIN=auto
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY model/ ./model/
COPY workflow/ ./workflow/
COPY store/ ./store/
COPY tasks/ ./tasks/
COPY server/ ./server/
COPY examples/server/ ./examples/server/

ARG TARGETOS=linux
ARG TARGETARCH=amd64

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/yaaf-wf-server ./examples/server

# ==============================================================================
# Stage 3: Minimal Non-Root Production Image (Docker Hub & Google Cloud Run)
# ==============================================================================
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 -H appuser

WORKDIR /app

COPY --from=go-builder /out/yaaf-wf-server /app/yaaf-wf-server
COPY --from=ui-builder /src/examples/ui/dist/yaaf-wf-ui/browser /app/ui

# Optional build-time defaults (can always be overridden at runtime on Docker / Cloud Run)
ARG PORT=8080
ARG UI_DIR=/app/ui
ARG DATABASE_URI=""
ARG RDS_INSTANCE_NAME=""
ARG MAX_DB_CONNECTIONS=10
ARG DATACACHE_URI=""
ARG MESSAGING_URI=""
ARG WF_SHARD_KEY=""
ARG SEED_DATA=true
ARG SCHEDULER_ENABLED=true
ARG LOG_LEVEL=INFO
ARG LOG_JSON_FORMAT=true

ENV PORT=${PORT} \
    UI_DIR=${UI_DIR} \
    DATABASE_URI=${DATABASE_URI} \
    RDS_INSTANCE_NAME=${RDS_INSTANCE_NAME} \
    MAX_DB_CONNECTIONS=${MAX_DB_CONNECTIONS} \
    DATACACHE_URI=${DATACACHE_URI} \
    MESSAGING_URI=${MESSAGING_URI} \
    WF_SHARD_KEY=${WF_SHARD_KEY} \
    SEED_DATA=${SEED_DATA} \
    SCHEDULER_ENABLED=${SCHEDULER_ENABLED} \
    LOG_LEVEL=${LOG_LEVEL} \
    LOG_JSON_FORMAT=${LOG_JSON_FORMAT}

USER appuser
EXPOSE 8080

ENTRYPOINT ["/app/yaaf-wf-server"]
