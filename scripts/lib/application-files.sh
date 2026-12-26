#!/usr/bin/env bash

# The files that the application provides and infra deploys. BATTLEFIELD_APPLICATION_DIR names
# the checkout of the application; by default it is this one. Scripts in other languages read
# the same variable.
application_dir="${BATTLEFIELD_APPLICATION_DIR:-$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)}"
if [[ "${application_dir}" != /* || ! -d "${application_dir}" ]]; then
  echo 'BATTLEFIELD_APPLICATION_DIR must be the absolute path of a checkout of the application.' >&2
  return 1
fi

application_manifests=(
  infra/deploy/base/application
  infra/deploy/base/application-monitoring
  infra/deploy/base/application-route
  infra/deploy/base/application-settings
  infra/deploy/base/migration
  infra/deploy/overlays/local/application
  infra/deploy/overlays/local/migration
)

# Copy the manifests of infra and of the application into one tree, so that the overlays find
# both. A checkout may hold private environment files, which are left out.
stage_manifests() {
  local root="$1" folder
  mkdir -p "${root}/infra/deploy"
  cp -R "${project_dir}/infra/deploy/base" "${project_dir}/infra/deploy/overlays" "${root}/infra/deploy/"
  for folder in "${application_manifests[@]}"; do
    rm -rf -- "${root:?}/${folder}"
    cp -R "${application_dir}/${folder}" "${root}/${folder}"
  done
  find "${root}/infra/deploy" -name '*.env' -delete
}
