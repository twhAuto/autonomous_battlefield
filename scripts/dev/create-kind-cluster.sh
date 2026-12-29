#!/usr/bin/env bash
# Starts the registered local Kind cluster, or creates and registers a first one, and installs
# the gateway controller. Never replaces a cluster, a registration or their data.

set -Eeuo pipefail
umask 077

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/dev/local-cluster.sh"
[[ "$#" == 0 && "${DEPLOY_ENV:-dev}" == dev ]] || {
  echo 'Usage: create-kind-cluster.sh (dev only; recreation is not supported)' >&2
  exit 1
}

wait_for_cluster() {
  for _ in {1..30}; do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  "$@" >/dev/null
}

# Write the registration beside a kubeconfig of its own. The profile comes last, because its
# presence means that the registration is complete.
register() {
  local directory uid
  directory="$(dirname -- "${local_cluster_profile}")"
  [[ ! -e "${directory}/kubeconfig" ]] || {
    echo "${directory}/kubeconfig exists without its deployment.env; restore that file or move the kubeconfig away." >&2
    exit 1
  }
  mkdir -p "${directory}"
  stage="$(mktemp -d "${directory}/.register.XXXXXX")"
  trap 'rm -rf -- "${stage}"' EXIT
  export KUBECONFIG="${stage}/kubeconfig"
  kind get kubeconfig --name "${KIND_CLUSTER_NAME}" >"${KUBECONFIG}"
  kubectl config rename-context "kind-${KIND_CLUSTER_NAME}" battlefield-dev >/dev/null
  wait_for_cluster local_cluster_uid battlefield-dev
  uid="$(local_cluster_uid battlefield-dev)"
  cat >"${stage}/deployment.env" <<PROFILE
BF_ENV=dev
BF_DRIVER=kind
BF_CONTEXT=battlefield-dev
BF_CLUSTER=${KIND_CLUSTER_NAME}
BF_UID=${uid}
BF_DOCKER_HOST=${DOCKER_HOST}
BF_URL=${TARGET_URL:-http://battlefield.localhost:8888}
BF_KUBECONFIG=kubeconfig
BF_DISPOSABLE=0
PROFILE
  mv -n -- "${stage}/kubeconfig" "${directory}/kubeconfig"
  mv -n -- "${stage}/deployment.env" "${local_cluster_profile}"
  echo "Registered the cluster in ${local_cluster_profile}"
}

if [[ -f "${local_cluster_profile}" ]]; then
  local_cluster_load
else
  export KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-battlefield}"
  export DOCKER_HOST="${DOCKER_HOST:-$(docker context inspect "${DOCKER_CONTEXT:-$(docker context show)}" --format '{{.Endpoints.docker.Host}}')}"
  [[ "${DOCKER_HOST}" == unix:///* ]] || { echo 'Dev needs a local Docker socket.' >&2; exit 1; }
  unset DOCKER_CONTEXT
fi
docker info >/dev/null 2>&1 || { echo 'Start Docker or its WSL integration first.' >&2; exit 1; }

nodes="$(docker ps -a --filter "label=io.x-k8s.kind.cluster=${KIND_CLUSTER_NAME}" --format '{{.Names}}')"
if [[ -n "${nodes}" ]]; then
  while IFS= read -r node; do
    if [[ "$(docker inspect --format '{{.State.Running}}' "${node}")" != true ]]; then
      docker start "${node}" >/dev/null
    fi
  done <<<"${nodes}"
else
  [[ ! -f "${local_cluster_profile}" ]] || { echo 'Registered cluster is missing; refusing to replace its identity or data.' >&2; exit 1; }
  kind create cluster --name "${KIND_CLUSTER_NAME}" --config "${project_dir}/infra/deploy/kind.yaml"
fi
[[ -f "${local_cluster_profile}" ]] || register

local_cluster_load
# A cluster that was stopped needs a moment before it answers.
wait_for_cluster local_cluster_verify
local_cluster_verify_docker

version="${ENVOY_GATEWAY_VERSION:-v1.9.0}"
[[ "${version}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo 'ENVOY_GATEWAY_VERSION must look like v1.2.3.' >&2; exit 1; }
kubectl --context "${KUBERNETES_CONTEXT}" apply --server-side -f "https://github.com/envoyproxy/gateway/releases/download/${version}/install.yaml"
kubectl --context "${KUBERNETES_CONTEXT}" wait --namespace envoy-gateway-system --for=condition=Available deployment/envoy-gateway --timeout=300s
echo "Local cluster ready. Next: ./scripts/dev/prepare-dev-secrets.sh, then ./scripts/dev/deploy-local.sh (${TARGET_URL})."
