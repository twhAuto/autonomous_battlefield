# shellcheck shell=bash
# The registered local Kind cluster. The scripts in this folder source this file, so that they
# work on that cluster only, whatever the shell's current context is.
#
# The registration is outside the checkout, in literal BF_NAME=value lines. The infrastructure
# repository reads the same file to run monitoring on this cluster, so both must understand it.

local_cluster_profile="${BATTLEFIELD_ENV_FILE:-${HOME}/.config/autonomous-battlefield/dev/deployment.env}"
local_cluster_fields=(BF_ENV BF_DRIVER BF_CONTEXT BF_CLUSTER BF_UID BF_DOCKER_HOST BF_URL BF_KUBECONFIG BF_DISPOSABLE)

local_cluster_error() { echo "Local cluster: $*" >&2; return 1; }

# Read the registration and select its cluster, Docker daemon and address.
local_cluster_load() {
  local line key field pair
  [[ "${DEPLOY_ENV:-dev}" == dev ]] || { local_cluster_error 'this command is for dev only; production has its own repository.'; return 1; }
  [[ -f "${local_cluster_profile}" ]] || { local_cluster_error "missing ${local_cluster_profile}; run ./scripts/dev/create-kind-cluster.sh."; return 1; }
  unset "${local_cluster_fields[@]}"
  while IFS= read -r line || [[ -n "${line}" ]]; do
    [[ -n "${line}" && "${line}" != \#* ]] || continue
    key="${line%%=*}"
    [[ "${line}" == *=* && " ${local_cluster_fields[*]} " == *" ${key} "* ]] || { local_cluster_error "unknown setting in ${local_cluster_profile}: ${key}"; return 1; }
    printf -v "${key}" '%s' "${line#*=}"
  done <"${local_cluster_profile}"
  [[ "${BF_ENV:-}" == dev && "${BF_DRIVER:-kind}" == kind ]] || { local_cluster_error "${local_cluster_profile} does not describe a dev Kind cluster."; return 1; }
  for field in BF_CONTEXT BF_CLUSTER BF_UID BF_DOCKER_HOST BF_URL BF_KUBECONFIG; do
    [[ -n "${!field:-}" ]] || { local_cluster_error "${local_cluster_profile} has no ${field}."; return 1; }
  done
  [[ "${BF_DOCKER_HOST}" == unix:///* ]] || { local_cluster_error 'dev needs a local Docker socket.'; return 1; }

  for pair in KUBERNETES_CONTEXT=BF_CONTEXT KIND_CLUSTER_NAME=BF_CLUSTER DOCKER_HOST=BF_DOCKER_HOST TARGET_URL=BF_URL; do
    key="${pair%=*}" field="${pair#*=}"
    [[ -z "${!key:-}" || "${!key}" == "${!field}" ]] || { local_cluster_error "${key} differs from the registered value; unset it."; return 1; }
    export "${key}=${!field}"
  done
  # A Docker context would take precedence over DOCKER_HOST.
  unset DOCKER_CONTEXT
  [[ "${BF_KUBECONFIG}" == /* ]] || BF_KUBECONFIG="$(cd -- "$(dirname -- "${local_cluster_profile}")" && pwd)/${BF_KUBECONFIG}"
  [[ -f "${BF_KUBECONFIG}" ]] || { local_cluster_error "missing ${BF_KUBECONFIG}."; return 1; }
  export KUBECONFIG="${BF_KUBECONFIG}"
}

local_cluster_uid() { kubectl --context "$1" --request-timeout=10s get namespace kube-system -o 'jsonpath={.metadata.uid}'; }

# Stop unless the registered address still leads to the registered cluster.
local_cluster_verify() {
  local uid
  uid="$(local_cluster_uid "${KUBERNETES_CONTEXT}")" || { local_cluster_error 'it does not answer. ./scripts/dev/create-kind-cluster.sh starts it.'; return 1; }
  [[ "${uid}" == "${BF_UID}" ]] || { local_cluster_error 'cluster identity mismatch; refusing to operate.'; return 1; }
}

# Stop unless the Kind cluster in Docker is the registered one too.
local_cluster_verify_docker() {
  local config uid=''
  docker info >/dev/null 2>&1 || { local_cluster_error 'Docker is unavailable. Start Docker or its WSL integration.'; return 1; }
  config="$(mktemp)" || return 1
  if kind get kubeconfig --name "${KIND_CLUSTER_NAME}" >"${config}"; then
    uid="$(KUBECONFIG="${config}" local_cluster_uid "kind-${KIND_CLUSTER_NAME}")" || true
  fi
  rm -f -- "${config}"
  [[ "${uid}" == "${BF_UID}" ]] || { local_cluster_error 'the Kind cluster in Docker is not the registered cluster.'; return 1; }
}

kube() { kubectl --context "${KUBERNETES_CONTEXT}" --namespace battlefield "$@"; }
