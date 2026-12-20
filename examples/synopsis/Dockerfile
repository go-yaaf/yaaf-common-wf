# syntax=docker/dockerfile:1

# Build from the repository root:
#   docker build -f examples/synopsis/Dockerfile -t yaaf-wf-synopsis .
#   docker run --rm -p 8090:8090 yaaf-wf-synopsis

# ==============================================================================
# Stage 1: Build Go Synopsis Server Binary (web UI is embedded via go:embed)
# ==============================================================================
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS go-builder

ENV GOTOOLCHAIN=auto
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY model/ ./model/
COPY workflow/ ./workflow/
COPY store/ ./store/
COPY examples/synopsis/ ./examples/synopsis/

ARG TARGETOS=linux
ARG TARGETARCH=amd64

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/yaaf-wf-synopsis ./examples/synopsis

# ==============================================================================
# Stage 2: Minimal Non-Root Production Image (Docker Hub & Google Cloud Run)
# ==============================================================================
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 -H appuser

WORKDIR /app

COPY --from=go-builder /out/yaaf-wf-synopsis /app/yaaf-wf-synopsis

# Cloud Run injects PORT at runtime; the binary only accepts the -port flag
ENV PORT=8090

USER appuser
EXPOSE 8090

ENTRYPOINT ["/bin/sh", "-c", "exec /app/yaaf-wf-synopsis -port \"${PORT}\""]
