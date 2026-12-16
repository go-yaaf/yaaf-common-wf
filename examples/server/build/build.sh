#!/usr/bin/env bash
set -euo pipefail

# Resolve repository root regardless of current working directory
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"

DOCKER_USER="${DOCKER_USER:-yourdockerhubuser}"
IMAGE_NAME="${IMAGE_NAME:-yaaf-wf-server}"
TAG="${TAG:-latest}"
PLATFORM="${PLATFORM:-linux/amd64}"
PUSH="${PUSH:-false}"

FULL_IMAGE="${DOCKER_USER}/${IMAGE_NAME}:${TAG}"

echo "Building ${FULL_IMAGE} for platform ${PLATFORM}..."

BUILD_ARGS=(
  --platform "${PLATFORM}"
  -f "${SCRIPT_DIR}/Dockerfile"
  -t "${FULL_IMAGE}"
)

if [[ -n "${DATABASE_URI:-}" ]]; then
  BUILD_ARGS+=(--build-arg "DATABASE_URI=${DATABASE_URI}")
fi
if [[ -n "${SEED_DATA:-}" ]]; then
  BUILD_ARGS+=(--build-arg "SEED_DATA=${SEED_DATA}")
fi

if [[ "${PUSH}" == "true" ]]; then
  BUILD_ARGS+=(--push)
else
  # Note: --load requires single-platform builds (default: linux/amd64 for Cloud Run)
  BUILD_ARGS+=(--load)
fi

docker buildx build "${BUILD_ARGS[@]}" "${REPO_ROOT}"

echo "Done: ${FULL_IMAGE}"
if [[ "${PUSH}" != "true" ]]; then
  echo "Run locally:"
  echo "  docker run --rm -p 8080:8080 -e DATABASE_URI='postgresql://...' ${FULL_IMAGE}"
  echo "Push to Docker Hub:"
  echo "  PUSH=true DOCKER_USER=${DOCKER_USER} TAG=${TAG} ${SCRIPT_DIR}/build.sh"
fi
