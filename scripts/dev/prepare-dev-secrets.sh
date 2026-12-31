#!/usr/bin/env bash
# Writes the project-root .env for local development. Logins and passwords that the registered
# cluster already uses are kept, and the rest get random values. An existing .env only gets the
# database logins that it lacks.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/dev/local-cluster.sh"
local_cluster_load
local_cluster_verify

settings="${project_dir}/scripts/dev/local-settings.cjs"
env_file="${project_dir}/.env"
if [[ -f "${env_file}" ]]; then
  node "${project_dir}/scripts/dev/add-database-logins.cjs" "${env_file}"
  node "${settings}" check "${env_file}"
  echo 'Project .env already exists; its other settings are unchanged.'
  exit 0
fi

database_volume="$(kube get pvc data-battlefield-postgres-0 --ignore-not-found -o name)"
# In a step of its own, so that a failed request stops here instead of looking like no Secrets.
live_secrets="$(kube get secret battlefield-database battlefield-auth battlefield-ai --ignore-not-found -o json)"
printf '%s' "${live_secrets}" | node "${settings}" create "${env_file}" "${database_volume}"
echo 'Project .env is ready. Credentials that the cluster already uses were kept.'
