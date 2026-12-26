#!/usr/bin/env bash
# Renders and rolls out the monitoring stack of a registered environment, without the
# application or its secrets. In production, scripts/infra/observability.py calls it for a
# reviewed plan.
#
#   observability.sh render DIRECTORY   write the manifests a rollout applies
#   observability.sh kibana-needs       print restart, setup, unchanged or unknown
#   observability.sh rollout            apply the manifests and wait until everything runs

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
action="${1:-}"
case "${action}:$#" in
  render:2|kibana-needs:1|rollout:1) ;;
  *) echo "Usage: $0 render DIRECTORY | kibana-needs | rollout" >&2; exit 2 ;;
esac

source "${project_dir}/scripts/lib/deployment-environment.sh"
battlefield_env_preflight
if [[ "${action}" == rollout && "${DEPLOY_ENV}" == production ]]; then
  python3 "${project_dir}/scripts/infra/operation-lock.py" --check
fi
source "${project_dir}/scripts/lib/deployment-components.sh"
source "${project_dir}/scripts/cd/lib/kubernetes-deployment.sh"

# The library reads these.
namespace="${KUBERNETES_NAMESPACE}"
logging_namespace="${LOGGING_NAMESPACE:-battlefield-logging}"
kube_context="${KUBERNETES_CONTEXT}"
image_source="${IMAGE_SOURCE}"
rollout_timeout="${ROLLOUT_TIMEOUT:-300s}"
observability_rollout_timeout="${OBSERVABILITY_ROLLOUT_TIMEOUT:-900s}"
rollback_on_failure=0
application_update_started=0
runtime_dir=""
rollout_overlays=""
rollout_pids=()

deployment_components_select observability deployment
trap cluster_deploy_cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cluster_deploy_prepare_overlays

case "${action}" in
  render)
    for part in observability logging-collector; do
      kubectl kustomize "${rollout_overlays}/${part}" >"$2/${part}.yaml"
    done
    cp "${runtime_dir}/infra/deploy/base/observability/kibana/setup-job.yaml" "$2/kibana-setup.yaml"
    ;;
  kibana-needs)
    # Only Elasticsearch knows its store. A rollout waits for it; a plan does not.
    rollout_timeout=10s
    if ! wanted="$(cluster_deploy_kibana_wanted_record)"; then
      echo unknown
      exit 0
    fi
    cluster_deploy_kibana_needs "${wanted}"
    ;;
  rollout)
    cluster_deploy_observability
    ;;
esac
