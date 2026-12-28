#!/usr/bin/env bash
# Scans the locally built application images with Trivy for vulnerabilities that have a fix.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
trivy_image_override="${TRIVY_IMAGE:-}"
# shellcheck source=scripts/ci/tool-versions.env
source "${project_dir}/scripts/ci/tool-versions.env"

backend_image="${BACKEND_IMAGE:-autonomous-battlefield-backend}"
frontend_image="${FRONTEND_IMAGE:-autonomous-battlefield-frontend}"
image_tag="${1:-${IMAGE_TAG:-$(git -C "${project_dir}" rev-parse HEAD)}}"
trivy_image="${trivy_image_override:-${TRIVY_IMAGE}}"
trivy_cache_volume="${TRIVY_CACHE_VOLUME:-autonomous-battlefield-trivy-cache}"

require_command() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "Required command not found: $1" >&2
    exit 1
  fi
}

require_command docker
require_command git

if [[ "$#" -gt 1 ]]; then
  echo "Usage: $0 [full-git-sha]" >&2
  exit 1
fi

if [[ ! "${image_tag}" =~ ^[0-9a-f]{40}$ ]]; then
  echo "The image tag must be a full 40-character lowercase Git commit SHA." >&2
  exit 1
fi

if [[ ! "${trivy_cache_volume}" =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]*$ ]]; then
  echo "Invalid Trivy cache volume name: ${trivy_cache_volume}" >&2
  exit 1
fi

scan_image() {
  local image="$1"

  if ! docker image inspect "${image}" >/dev/null 2>&1; then
    echo "Local image not found: ${image}" >&2
    exit 1
  fi

  echo "Scanning ${image} for fixable HIGH and CRITICAL vulnerabilities..."
  docker run --rm \
    --volume /var/run/docker.sock:/var/run/docker.sock \
    --volume "${trivy_cache_volume}:/root/.cache/trivy" \
    "${trivy_image}" \
    image \
    --exit-code 1 \
    --ignore-unfixed \
    --no-progress \
    --scanners vuln \
    --severity HIGH,CRITICAL \
    --timeout 10m \
    "${image}"
}

scan_image "${backend_image}:${image_tag}"
scan_image "${frontend_image}:${image_tag}"
