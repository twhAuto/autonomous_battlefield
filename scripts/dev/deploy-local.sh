#!/usr/bin/env bash
# Builds the working tree and deploys it to the registered local cluster: Secrets from .env,
# PostgreSQL and the gateway, the database migration, then the application. Ends with
# check-local.sh. Monitoring on the cluster is not changed.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/dev/local-cluster.sh"
local_cluster_load
local_cluster_verify
local_cluster_verify_docker

env_file="${project_dir}/.env"
[[ -f "${env_file}" ]] || { echo 'Project .env is missing; run ./scripts/dev/prepare-dev-secrets.sh first.' >&2; exit 1; }
node "${project_dir}/scripts/dev/local-settings.cjs" check "${env_file}"
kube get crd gateways.gateway.networking.k8s.io envoyproxies.gateway.envoyproxy.io >/dev/null || {
  echo 'The cluster has no gateway controller; run ./scripts/dev/create-kind-cluster.sh first.' >&2
  exit 1
}

timeout="${ROLLOUT_TIMEOUT:-300s}"
image_tag="$(git -C "${project_dir}" rev-parse HEAD)"
images=("autonomous-battlefield-backend:${image_tag}" "autonomous-battlefield-frontend:${image_tag}")
deployments=(api engine agent ai-gateway frontend)

# The manifests name the production environment and a placeholder image tag.
render() {
  kubectl kustomize "${project_dir}/infra/deploy/overlays/local/$1" | sed -E \
    -e "s/^( *image: autonomous-battlefield-(backend|frontend)):dev$/\1:${image_tag}/" \
    -e 's/^( *value: )production$/\1dev/'
}

ALLOW_DIRTY=1 "${project_dir}/scripts/ci/build-images.sh"

echo
echo "Loading the images into the Kind cluster ${KIND_CLUSTER_NAME}..."
# Builds of uncommitted changes share one tag, and a node keeps the first image it got for it.
while IFS= read -r node; do
  docker exec "${node}" crictl rmi "${images[@]}" >/dev/null 2>&1 || true
done < <(kind get nodes --name "${KIND_CLUSTER_NAME}")
kind load docker-image "${images[@]}" --name "${KIND_CLUSTER_NAME}"

echo
echo 'Applying Secrets, settings, PostgreSQL and the gateway...'
kube apply -f "${project_dir}/infra/local/cluster/namespace.yaml"
node "${project_dir}/scripts/dev/local-settings.cjs" secrets "${env_file}" | kube apply -f -
kube apply -k "${project_dir}/infra/local/cluster"
kube rollout status statefulset/battlefield-postgres --timeout="${timeout}"

echo
echo 'Migrating the database...'
kube delete job/battlefield-migrate --ignore-not-found
render migration | kube apply -f -
migrated=0
kube wait --for=condition=complete job/battlefield-migrate --timeout="${timeout}" || migrated=$?
kube logs job/battlefield-migrate
[[ "${migrated}" == 0 ]] || { echo 'The migration did not complete; the application was not changed.' >&2; exit 1; }

echo
echo 'Deploying the application...'
render application | kube apply -f -
# Pods read Secrets and settings only when they start.
kube rollout restart "${deployments[@]/#/deployment/battlefield-}"
for deployment in "${deployments[@]}"; do
  kube rollout status "deployment/battlefield-${deployment}" --timeout="${timeout}"
done
kube wait --for=condition=Programmed gateway/battlefield-local --timeout="${timeout}"

echo
"${project_dir}/scripts/dev/check-local.sh"
echo "The game runs at ${TARGET_URL}"
