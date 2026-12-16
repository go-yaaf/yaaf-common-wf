#!/usr/bin/env bash
set -euo pipefail

# Deploy yaaf-wf-server container to Google Cloud Run.
#
# Required environment variables:
#   PROJECT_ID   - Google Cloud project ID
#   IMAGE        - Container image reference (e.g. us-central1-docker.pkg.dev/<PROJECT_ID>/dockerhub-remote/<USER>/yaaf-wf-server:latest
#                  or docker.io/<USER>/yaaf-wf-server:latest via Cloud Run Docker Hub remote repo / Artifact Registry)
#
# Optional environment variables:
#   SERVICE_NAME        - Cloud Run service name (default: yaaf-wf-server)
#   REGION              - Cloud Run region (default: us-central1)
#   DATABASE_URI        - PostgreSQL connection URI (passed directly if DB_SECRET_NAME is unset)
#   DB_SECRET_NAME      - Secret Manager secret name holding DATABASE_URI (recommended for production)
#   RDS_INSTANCE_NAME   - Cloud SQL instance connection name (project:region:instance)
#   SEED_DATA           - Seed starter workflows & templates (default: true)
#   DATACACHE_URI       - Optional Redis URI for cache.op
#   MESSAGING_URI       - Optional Redis URI for mq.publish

: "${PROJECT_ID:?Set PROJECT_ID to your Google Cloud project ID}"
: "${IMAGE:?Set IMAGE to the Artifact Registry or Docker Hub remote-repo image URI}"

SERVICE_NAME="${SERVICE_NAME:-yaaf-wf-server}"
REGION="${REGION:-us-central1}"
SEED_DATA="${SEED_DATA:-true}"

ENV_VARS="SEED_DATA=${SEED_DATA},LOG_LEVEL=INFO,LOG_JSON_FORMAT=true"
if [[ -n "${DATABASE_URI:-}" && -z "${DB_SECRET_NAME:-}" ]]; then
  ENV_VARS="${ENV_VARS},DATABASE_URI=${DATABASE_URI}"
fi
if [[ -n "${RDS_INSTANCE_NAME:-}" ]]; then
  ENV_VARS="${ENV_VARS},RDS_INSTANCE_NAME=${RDS_INSTANCE_NAME}"
fi
if [[ -n "${DATACACHE_URI:-}" ]]; then
  ENV_VARS="${ENV_VARS},DATACACHE_URI=${DATACACHE_URI}"
fi
if [[ -n "${MESSAGING_URI:-}" ]]; then
  ENV_VARS="${ENV_VARS},MESSAGING_URI=${MESSAGING_URI}"
fi

DEPLOY_ARGS=(
  run deploy "${SERVICE_NAME}"
  --project "${PROJECT_ID}"
  --region "${REGION}"
  --image "${IMAGE}"
  --port 8080
  --allow-unauthenticated
  --cpu 1
  --memory 512Mi
  --set-env-vars "${ENV_VARS}"
)

if [[ -n "${DB_SECRET_NAME:-}" ]]; then
  DEPLOY_ARGS+=(--set-secrets "DATABASE_URI=${DB_SECRET_NAME}:latest")
fi

if [[ -n "${RDS_INSTANCE_NAME:-}" ]]; then
  DEPLOY_ARGS+=(--add-cloudsql-instances "${RDS_INSTANCE_NAME}")
fi

gcloud "${DEPLOY_ARGS[@]}"
