#!/usr/bin/env bash
# Builds and pushes the application images whose sources changed since the latest release,
# reuses the others, and records both references for downstream scans and deployment.
# REBUILD_IMAGES=true builds both.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/lib/image-metadata.sh"
published_image_repositories
backend_image="${published_backend_image}"
frontend_image="${published_frontend_image}"
image_tag="${IMAGE_TAG:-$(git -C "${project_dir}" rev-parse HEAD)}"
platform="${IMAGE_PLATFORM:-linux/amd64}"
builder="${BUILDX_BUILDER:-battlefield-jenkins}"
artifact_dir="${BUILD_ARTIFACT_DIR:-${project_dir}/artifacts/build}"
source_url="$(image_source_url "${project_dir}")"
[[ -n "${source_url}" ]] || { echo 'Set SOURCE_URL or configure origin before publishing images.' >&2; exit 1; }

mkdir -p "${artifact_dir}"
: >"${artifact_dir}/images.env"

for command in docker git sed; do
  if ! command -v "${command}" >/dev/null 2>&1; then
    echo "Required publish command not found: ${command}" >&2
    exit 1
  fi
done
if [[ ! "${image_tag}" =~ ^[0-9a-f]{40}$ ]] || [[ "${image_tag}" != "$(git -C "${project_dir}" rev-parse HEAD)" ]]; then
  echo "IMAGE_TAG must be the checked-out full Git commit SHA." >&2
  exit 1
fi
if [[ -n "$(git -C "${project_dir}" status --porcelain --untracked-files=normal)" && "${ALLOW_DIRTY:-0}" != "1" ]]; then
  echo "The Git worktree must be clean before publishing commit-addressed artifacts." >&2
  exit 1
fi
if ! docker buildx inspect "${builder}" >/dev/null 2>&1; then
  docker buildx create --name "${builder}" --driver docker-container >/dev/null
fi
docker buildx inspect --builder "${builder}" --bootstrap >/dev/null

publish() {
  local component="$1"
  local image="$2"
  local context="$3"
  local metadata="${artifact_dir}/${component}-build-metadata.json"
  local digest

  # Rerun the runtime stage: a cached `apk upgrade` layer keeps packages that have since had security fixes.
  docker buildx build --builder "${builder}" \
    --no-cache-filter runtime \
    --platform "${platform}" \
    --push \
    --sbom=true \
    --attest type=provenance,mode=max,version=v0.2 \
    --metadata-file "${metadata}" \
    --label "org.opencontainers.image.source=${source_url}" \
    --label "org.opencontainers.image.revision=${image_tag}" \
    --label "org.opencontainers.image.version=${image_tag}" \
    --tag "${image}:${image_tag}" \
    "${context}"

  digest="$(sed -n 's/.*"containerimage.digest"[[:space:]]*:[[:space:]]*"\(sha256:[0-9a-f]\{64\}\)".*/\1/p' "${metadata}" | head -1)"
  if [[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]; then
    echo "Could not extract the published ${component} manifest digest." >&2
    exit 1
  fi
  printf '%s_IMAGE_REF=%s@%s\n' "${component^^}" "${image}" "${digest}" >>"${artifact_dir}/images.env"
  printf '%s_IMAGE_TAG=%s:%s\n' "${component^^}" "${image}" "${image_tag}" >>"${artifact_dir}/images.env"
  printf '%s_IMAGE_REVISION=%s\n' "${component^^}" "${image_tag}" >>"${artifact_dir}/images.env"
}

if [[ "${REBUILD_IMAGES:-false}" != true ]]; then
  python3 "${project_dir}/scripts/ci/reuse-images.py" "${image_tag}" "${backend_image}" "${frontend_image}" \
    >"${artifact_dir}/images.env"
fi
reused="$(<"${artifact_dir}/images.env")"
[[ "${reused}" == *BACKEND_IMAGE_REF=* ]] || publish backend "${backend_image}" "${project_dir}/backend"
[[ "${reused}" == *FRONTEND_IMAGE_REF=* ]] || publish frontend "${frontend_image}" "${project_dir}/frontend"

echo "Image references:"
sed 's/^/  /' "${artifact_dir}/images.env"
