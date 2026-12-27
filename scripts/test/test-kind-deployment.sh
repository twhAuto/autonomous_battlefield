#!/usr/bin/env bash
# Exercises deployment helpers with command doubles, including targeted overlays, rollout
# failure, and cancellation cleanup.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
test_dir="$(mktemp -d "${TMPDIR:-/tmp}/autonomous-battlefield-kind-deployment-test.XXXXXX")"

if [[ ! -x "${project_dir}/scripts/cd/apply-kyverno-policy.sh" ]]; then
  echo "The Kyverno policy installer must be executable." >&2
  exit 1
fi
if ! grep -Fq -- '--server-side' "${project_dir}/scripts/cd/apply-kyverno-policy.sh"; then
  echo "The Kyverno installer must use server-side apply for its large CRDs." >&2
  exit 1
fi
if ! grep -Fq -- '--for=condition=Available' "${project_dir}/scripts/cd/apply-kyverno-policy.sh"; then
  echo "The Kyverno installer must wait for controller availability." >&2
  exit 1
fi
if ! grep -Fq 'imageRegistryCredentials:' \
  "${project_dir}/infra/deploy/overlays/jenkins/kyverno/verify-images.yaml.template"; then
  echo "The Kyverno policy must declare credentials for private GHCR verification." >&2
  exit 1
fi
if ! grep -Fq 'OBSERVABILITY_ROLLOUT_TIMEOUT:-900s' \
  "${project_dir}/scripts/cd/deploy.sh"; then
  echo "Cold observability deployment must have a dedicated rollout budget." >&2
  exit 1
fi
if ! grep -Fq 'cluster_deploy_report_workload_failure' \
  "${project_dir}/scripts/cd/lib/kubernetes-deployment.sh"; then
  echo "Observability rollout failures must emit workload diagnostics." >&2
  exit 1
fi
elasticsearch_deployment="${project_dir}/infra/deploy/base/observability/elasticsearch/deployment.yaml"
if ! grep -Fq 'name: prepare-elasticsearch-config' "${elasticsearch_deployment}"; then
  echo "Elasticsearch must prepare a writable configuration directory." >&2
  exit 1
fi
if grep -Fq 'subPath: elasticsearch.yml' "${elasticsearch_deployment}"; then
  echo "Elasticsearch configuration must not leave its keystore directory read-only." >&2
  exit 1
fi
prometheus_config="${project_dir}/infra/deploy/base/observability/prometheus/prometheus.yml"
prometheus_rbac="${project_dir}/infra/deploy/base/observability/prometheus/rbac.yaml"
if ! grep -Fq 'job_name: kubernetes-cadvisor' "${prometheus_config}" \
  || ! grep -Fq 'metrics_path: /metrics/cadvisor' "${prometheus_config}" \
  || ! grep -Fq 'role: node' "${prometheus_config}"; then
  echo "Prometheus must discover Kubernetes nodes and scrape kubelet cAdvisor metrics." >&2
  exit 1
fi
if ! grep -Fq 'nodes/metrics' "${prometheus_rbac}"; then
  echo "Prometheus must have narrowly scoped kubelet metrics permission." >&2
  exit 1
fi
if grep -Fq 'nodes/proxy' "${prometheus_rbac}" \
  || grep -Fq '/api/v1/nodes/' "${prometheus_config}"; then
  echo "Prometheus must scrape the kubelet directly instead of receiving broad node proxy access." >&2
  exit 1
fi
if grep -rnE '\.\./\.\./(local|k3s)(/|$)' "${project_dir}/infra/deploy/overlays"; then
  echo "An environment's overlay must build on the base, not on another environment." >&2
  exit 1
fi

cleanup() {
  chmod -R u+w "${test_dir}" 2>/dev/null || true
  rm -rf -- "${test_dir}"
}
trap cleanup EXIT INT TERM

# Match the deployment entry point's helper dependencies without running preflight.
# shellcheck source=scripts/lib/deployment-environment.sh
source "${project_dir}/scripts/lib/deployment-environment.sh"
# Overlay tests must not inherit host configuration or query a live cluster.
LANGFUSE_ENABLED=0

# shellcheck source=scripts/cd/lib/kubernetes-deployment.sh
source "${project_dir}/scripts/cd/lib/kubernetes-deployment.sh"
# shellcheck source=scripts/lib/deployment-components.sh
source "${project_dir}/scripts/lib/deployment-components.sh"

secret_file="${test_dir}/jenkins-credential"
target_file="${test_dir}/secret.env"
database_url='postgres://battlefield:password@postgres:5432/battlefield?sslmode=disable'

printf 'DATABASE_URL=%s\n' "${database_url}" >"${secret_file}"
chmod 400 "${secret_file}"

cluster_deploy_prepare_database_secret "${target_file}" >/dev/null

if [[ "$(stat -c '%a' "${target_file}")" != "600" ]]; then
  echo "Staged database secret must have mode 600." >&2
  exit 1
fi

if ! grep -Fxq "AI_GATEWAY_DATABASE_URL=${database_url}" "${target_file}"; then
  echo "Staged database secret did not inherit DATABASE_URL for AI_GATEWAY_DATABASE_URL." >&2
  exit 1
fi

if [[ "$(grep -c '^AI_GATEWAY_DATABASE_URL=' "${target_file}")" != "1" || "$(grep -c '^MCP_DATABASE_URL=' "${target_file}")" != "1" ]] ||
  ! grep -Fxq "MCP_DATABASE_URL=${database_url}" "${target_file}"; then
  echo "Staged database secret must contain one AI_GATEWAY_DATABASE_URL and a matching legacy MCP_DATABASE_URL." >&2
  exit 1
fi

legacy_url='postgres://legacy-gateway:password@postgres:5432/battlefield?sslmode=disable'
chmod 600 "${secret_file}"
printf 'DATABASE_URL=%s\nMCP_DATABASE_URL=%s\n' "${database_url}" "${legacy_url}" >"${secret_file}"
cluster_deploy_prepare_database_secret "${target_file}" >/dev/null
if ! grep -Fxq "AI_GATEWAY_DATABASE_URL=${legacy_url}" "${target_file}" || ! grep -Fxq "MCP_DATABASE_URL=${legacy_url}" "${target_file}"; then
  echo "Staged database secret must carry the legacy MCP_DATABASE_URL under both names." >&2
  exit 1
fi
printf 'DATABASE_URL=%s\nMCP_DATABASE_URL=%s\nAI_GATEWAY_DATABASE_URL=%s\n' "${database_url}" "${legacy_url}" "${database_url}" >"${secret_file}"
if cluster_deploy_prepare_database_secret "${target_file}" >/dev/null 2>&1; then
  echo "Conflicting gateway database URLs were accepted." >&2
  exit 1
fi
printf 'DATABASE_URL=%s\n' "${database_url}" >"${secret_file}"
chmod 400 "${secret_file}"

image_source=registry
deploy_components=application
ai_secret_file="${secret_file}"
effective_backend_ref='ghcr.io/twh09/autonomous-battlefield-backend@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
effective_frontend_ref='ghcr.io/twh09/autonomous-battlefield-frontend@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
deployment_components_select "${deploy_components}" deployment
cluster_deploy_prepare_overlays
rendered="${test_dir}/registry-render.yaml"
kubectl kustomize "${runtime_dir}/infra/deploy/overlays/local/application" >"${rendered}"
if ! grep -Fq "ghcr.io/twh09/autonomous-battlefield-backend@sha256:aaaaaaaa" "${rendered}" ||
  ! grep -Fq "ghcr.io/twh09/autonomous-battlefield-frontend@sha256:bbbbbbbb" "${rendered}"; then
  echo "Registry deployment did not render immutable image digests." >&2
  exit 1
fi
# Every application workload labels its traces with the deployment environment.
if [[ "$(grep -A1 'name: BATTLEFIELD_ENVIRONMENT' "${rendered}" | grep -c 'value: dev')" != 4 ]] ||
  grep -A1 'name: BATTLEFIELD_ENVIRONMENT' "${rendered}" | grep -q 'value: \(production\|local\)'; then
  echo "Dev deployment did not label all four workloads BATTLEFIELD_ENVIRONMENT=dev." >&2
  exit 1
fi
rm -rf -- "${runtime_dir}"
runtime_dir=""

# Each targeted deployment stages only its selected overlays and dependencies.
for selection in application migration gateway observability infrastructure all; do
  deployment_components_select "${selection}" deployment
  cluster_deploy_kube() { return 0; }
  namespace=battlefield
  cluster_deploy_prepare_overlays >"${test_dir}/staging.log"
  for component in infrastructure migration application observability gateway; do
    overlay="${runtime_dir}/infra/deploy/overlays/local/${component}"
    if deployment_component_selected "${component}"; then
      [[ -d "${overlay}" ]]
      kubectl kustomize "${overlay}" >"${test_dir}/${component}.yaml"
    else
      [[ ! -e "${overlay}" ]]
    fi
  done
  [[ "$(ls "${runtime_dir}/infra/deploy/overlays")" == local ]]
  if deployment_component_selected application; then
    [[ -d "${rollback_overlay}" ]]
  else
    [[ ! -e "${rollback_overlay}" ]]
  fi
  if deployment_component_selected observability; then
    grep -Fq 'claimName: battlefield-elasticsearch-data' "${test_dir}/observability.yaml"
    grep -Fq 'kind: PersistentVolumeClaim' "${test_dir}/observability.yaml"
    # A content hash in the name replaces the pods that mount changed settings.
    for config in elasticsearch-config grafana-provisioning otel-collector-config prometheus-config tempo-config; do
      [[ "$(grep -Ec "name: battlefield-${config}-[a-z0-9]{10}\$" "${test_dir}/observability.yaml")" == 2 ]]
    done
    if grep -Fq 'kind: Job' "${test_dir}/observability.yaml"; then
      echo 'Setup Job must not start before observability readiness.' >&2
      exit 1
    fi
    [[ -f "${runtime_dir}/infra/deploy/base/observability/kibana/setup-job.yaml" ]]
    kubectl kustomize "${runtime_dir}/infra/deploy/overlays/local/logging-collector" >"${test_dir}/logging.yaml"
  else
    [[ ! -e "${runtime_dir}/infra/deploy/overlays/local/logging-collector" ]]
  fi
  # Only the inputs that the selected Secrets need are staged.
  staged_inputs="$(find "${runtime_dir}/infra" -name '*.env' -printf '%f\n' | sort | xargs)"
  if deployment_component_selected infrastructure; then
    [[ "${staged_inputs}" == 'ai-secret.env cache.env runtime.env secret.env' ]]
  else
    [[ -z "${staged_inputs}" ]]
  fi
  [[ ! -d "${runtime_dir}/infra/deploy/environments" ]]
  rm -rf -- "${runtime_dir}"
  runtime_dir=""
done

# Production staging must preserve the registered environment for child commands.
(
  unset BATTLEFIELD_SECRET_FILE BATTLEFIELD_AI_SECRET_FILE BATTLEFIELD_AUTH_SECRET_FILE
  unset KUBERNETES_CONTEXT KIND_CLUSTER_NAME KUBERNETES_NAMESPACE DOCKER_HOST DOCKER_CONTEXT
  unset TARGET_URL ZAP_TARGET_URL IMAGE_SOURCE ENFORCE_SUPPLY_CHAIN_POLICY
  registration="${test_dir}/production"
  mkdir -p "${registration}"
  printf 'DATABASE_URL=%s\nBATTLEFIELD_AUTH_MODE=cloudflare\nBATTLEFIELD_AUTH_ENABLED=true\n' "${database_url}" >"${registration}/.env"
  cp "${registration}/.env" "${registration}/original.env"
  touch "${registration}/kubeconfig"
  cat >"${registration}/deployment.env" <<PROFILE
BF_ENV=production
BF_CONTEXT=battlefield-production
BF_CLUSTER=battlefield
BF_UID=test-production-uid
BF_DOCKER_HOST=unix:///test/docker.sock
BF_URL=https://production.example.com
BF_KUBECONFIG=kubeconfig
BF_DISPOSABLE=0
PROFILE
  export DEPLOY_ENV=production BATTLEFIELD_ENV_FILE="${registration}/deployment.env"
  export KUBECONFIG="${registration}/kubeconfig"
  # Stub only the live identity read; profile loading and extraction remain real.
  kubectl() { printf '%s' test-production-uid; }
  export -f kubectl
  battlefield_env_preflight
  secret_file="${BATTLEFIELD_SECRET_FILE}"
  ai_secret_file="${BATTLEFIELD_AI_SECRET_FILE}"
  deployment_components_select infrastructure deployment
  cluster_deploy_prepare_overlays >"${test_dir}/auth-staging.log"
  trap 'rm -rf -- "${runtime_dir}"' EXIT
  bash -c 'source "$1"; battlefield_env_preflight' _ "${project_dir}/scripts/lib/deployment-environment.sh"
  [[ "${BATTLEFIELD_AUTH_SECRET_FILE}" == "${registration}/.env" ]]
  cmp "${registration}/original.env" "${registration}/.env"
  [[ "$(stat -c '%a' "${runtime_dir}/auth.env")" == 600 ]]
  printf 'BATTLEFIELD_AUTH_MODE=cloudflare\nBATTLEFIELD_AUTH_ENABLED=true\n' >"${test_dir}/expected-auth.env"
  cmp "${test_dir}/expected-auth.env" "${runtime_dir}/auth.env"
  cluster_deploy_kube() { printf '%s\n' "$*" >>"${test_dir}/auth-kube-calls"; }
  rollout_timeout=30s
  cluster_deploy_infrastructure >"${test_dir}/auth-apply.log"
  grep -Fq -- "--from-env-file=${runtime_dir}/auth.env" "${test_dir}/auth-kube-calls"
  rm -rf -- "${runtime_dir}"
  deployment_components_select gateway deployment
  cluster_deploy_prepare_overlays >"${test_dir}/auth-gateway.log"
  [[ -z "${staged_auth_secret_file}" ]]
)

# Langfuse selection must stage the matching collector configuration in either mode.
for langfuse_enabled in 0 1; do
  LANGFUSE_ENABLED="${langfuse_enabled}"
  deployment_components_select observability deployment
  cluster_deploy_prepare_overlays >"${test_dir}/staging.log"
  expected_collector="${project_dir}/infra/deploy/base/observability/otel-collector/config.yaml"
  if [[ "${langfuse_enabled}" == 1 ]]; then
    expected_collector="${project_dir}/infra/deploy/langfuse/collector-config.yaml"
  fi
  cmp "${expected_collector}" "${runtime_dir}/infra/deploy/base/observability/otel-collector/config.yaml"
  kubectl kustomize "${runtime_dir}/infra/deploy/overlays/local/observability" >"${test_dir}/langfuse-${langfuse_enabled}.yaml"
  rm -rf -- "${runtime_dir}"
  runtime_dir=""
done
LANGFUSE_ENABLED=0

# A pre-existing Available condition cannot substitute for completing an update.
namespace=battlefield
logging_namespace=battlefield-logging
rollout_timeout=30s
observability_rollout_timeout=90s
runtime_dir="${test_dir}"
rollout_overlays="${test_dir}/overlays"
setup_file="${runtime_dir}/infra/deploy/base/observability/kibana/setup-job.yaml"
mkdir -p "$(dirname -- "${setup_file}")"
cp "${project_dir}/infra/deploy/base/observability/kibana/setup-job.yaml" "${setup_file}"
kibana_record="${test_dir}/kibana-record"
: >"${kibana_record}"
cluster_deploy_kube() {
  local call="$*"
  printf '%s\n' "${call}" >>"${test_dir}/kube-calls"
  case "${call}" in
    'get job'*) printf '%s\n' "${job_condition:-Complete=True}" ;;
    'get deployment/battlefield-kibana'*jsonpath*) cat "${kibana_record}" ;;
    'annotate deployment/battlefield-kibana'*'/kibana-setup-') : >"${kibana_record}" ;;
    'annotate deployment/battlefield-kibana'*) printf '%s' "${call##*/kibana-setup=}" >"${kibana_record}" ;;
    'exec deployment/battlefield-elasticsearch'*filter_path=cluster_uuid) printf '{"cluster_uuid":"%s"}' "${live_store:-store-a}" ;;
    'exec deployment/battlefield-elasticsearch'*battlefield-kibana:5601*) [[ -z "${missing_object:-}" || "${call}" != *"${missing_object}" ]] ;;
    "rollout status ${failed_resource:-none}"*) return 1 ;;
  esac
}
cluster_deploy_wait_rollout() {
  cluster_deploy_kube rollout status "$@"
}
for failed_resource in '' deployment/battlefield-tempo deployment/battlefield-kibana; do
  : >"${test_dir}/kube-calls"
  status=0
  cluster_deploy_observability >"${test_dir}/observability.log" 2>&1 || status=$?
  for deployment in prometheus kube-state-metrics grafana otel-collector tempo elasticsearch; do
    grep -Fq "rollout status deployment/battlefield-${deployment} --namespace battlefield --timeout=90s" "${test_dir}/kube-calls"
  done
  if [[ -n "${failed_resource}" ]]; then
    [[ "${status}" == 1 ]]
    grep -Fq "describe ${failed_resource}" "${test_dir}/kube-calls"
    if grep -Fq 'get job battlefield-kibana-setup' "${test_dir}/kube-calls"; then
      echo 'Failed rollout proceeded to the setup job.' >&2
      exit 1
    fi
  else
    [[ "${status}" == 0 ]]
    grep -Fq 'rollout status daemonset/battlefield-fluent-bit' "${test_dir}/kube-calls"
    python3 - "${test_dir}/kube-calls" <<'CHECK'
import sys
calls = open(sys.argv[1]).read().splitlines()
def position(prefix):
    return next(i for i, line in enumerate(calls) if line.startswith(prefix))
assert position('rollout status deployment/battlefield-elasticsearch ') < position('rollout restart deployment/battlefield-kibana ')
assert position('rollout restart deployment/battlefield-kibana ') < position('rollout status deployment/battlefield-kibana ')
assert position('rollout status deployment/battlefield-kibana ') < position('delete job battlefield-kibana-setup ')
assert position('delete job battlefield-kibana-setup ') < position('apply --namespace battlefield -f ')
assert position('apply --namespace battlefield -f ') < position('get job battlefield-kibana-setup ')
CHECK
  fi
done
# Kibana restarts only for a store it was not set up against, and the setup job runs only when
# its definition changed, an object is gone or the previous attempt did not finish.
expect_kibana() {
  local name="$1" restart="$2" setup="$3" expected_status="${4:-0}" status=0 expected_record
  : >"${test_dir}/kube-calls"
  cluster_deploy_kibana >"${test_dir}/kibana.log" 2>&1 || status=$?
  expected_record="${live_store:-store-a} $(sha256sum <"${setup_file}" | cut -d' ' -f1)"
  [[ "${expected_status}" == 0 ]] || expected_record=""
  if [[ "${status}" != "${expected_status}" \
    || "$(grep -c '^rollout restart ' "${test_dir}/kube-calls")" != "${restart}" \
    || "$(grep -c '^delete job ' "${test_dir}/kube-calls")" != "${setup}" \
    || "$(grep -c '^apply ' "${test_dir}/kube-calls")" != "${setup}" \
    || "$(cat "${kibana_record}")" != "${expected_record}" ]]; then
    echo "Kibana rollout is wrong for: ${name} (status ${status}, record '$(cat "${kibana_record}")')." >&2
    cat "${test_dir}/kube-calls" "${test_dir}/kibana.log" >&2
    exit 1
  fi
}
failed_resource=""
: >"${kibana_record}"
expect_kibana 'first install' 1 1
expect_kibana 'unchanged repeat' 0 0
if grep -Fq 'annotate ' "${test_dir}/kube-calls"; then
  echo 'An unchanged rollout must not write to the Kibana Deployment.' >&2
  exit 1
fi
# Every object the rollout looks for must be one the setup job creates.
objects="$(sed -n 's#.*battlefield-kibana:5601/api/.*/##p' "${test_dir}/kube-calls" | sort -u)"
[[ "$(wc -l <<<"${objects}")" == 2 ]]
while read -r object; do
  grep -Fq "${object}" "${setup_file}"
  missing_object="${object}" expect_kibana "deleted ${object}" 0 1
done <<<"${objects}"
echo '# changed' >>"${setup_file}"
expect_kibana 'changed setup definition' 0 1
live_store=store-b
expect_kibana 'replaced Elasticsearch store' 1 1
echo '# changed again' >>"${setup_file}"
job_condition=Failed=True expect_kibana 'failed setup' 0 1 1
expect_kibana 'rollout after a failed setup' 1 1
# Elasticsearch answers before it has opened its store; that is not a new store.
status=0
live_store=_na_ rollout_timeout=1s cluster_deploy_kibana >"${test_dir}/kibana.log" 2>&1 || status=$?
[[ "${status}" == 1 ]]
grep -Fq 'did not report the ID of its store' "${test_dir}/kibana.log"
unset live_store

# Terminal Job failures return immediately and collect logs from every attempt.
job_condition=Failed=True
: >"${test_dir}/kube-calls"
status=0
cluster_deploy_wait_kibana_setup >"${test_dir}/job.log" 2>&1 || status=$?
[[ "${status}" == 1 ]]
grep -Fq 'describe job battlefield-kibana-setup' "${test_dir}/kube-calls"
grep -Fq 'logs --namespace battlefield -l job-name=battlefield-kibana-setup' "${test_dir}/kube-calls"
unset job_condition
runtime_dir=""

# Cancellation must stop child rollout waits and retain its nonzero status.
status=0
(
  runtime_dir=""
  rollback_on_failure=0
  sleep 30 &
  rollout_pids=("$!")
  printf '%s\n' "${rollout_pids[0]}" >"${test_dir}/rollout-pid"
  trap cluster_deploy_cleanup EXIT
  exit 143
) || status=$?
[[ "${status}" == 143 ]]
if kill -0 "$(cat "${test_dir}/rollout-pid")" 2>/dev/null; then
  echo 'Cancellation left a rollout wait running.' >&2
  exit 1
fi

# The pre-rename gateway alias moves to the new pods only after they are ready, and
# the legacy Deployment is retired after that. Fresh clusters route the alias at once.
for legacy_present in 1 0; do
  (
    : >"${test_dir}/app-calls"
    deployment_components_select application deployment
    namespace=battlefield
    rollout_timeout=30s
    force_restart=0
    image_tag=test
    current_backend_image=""
    runtime_dir="${test_dir}"
    rollout_overlays=""
    declare -A previous_revisions=()
    cluster_deploy_kube() {
      printf '%s\n' "$*" >>"${test_dir}/app-calls"
      if [[ "$1 $2" == 'get deployment/battlefield-mcp' && "${legacy_present}" == 1 ]]; then
        printf 'deployment.apps/battlefield-mcp\n'
      fi
    }
    cluster_deploy_application >/dev/null
  )
  python3 - "${test_dir}/app-calls" "${legacy_present}" <<'CHECK'
import sys
calls, legacy = open(sys.argv[1]).read().splitlines(), sys.argv[2] == '1'
alias = [i for i, c in enumerate(calls) if c.startswith('apply --namespace battlefield -f ') and c.endswith('/infra/deploy/transition/ai-gateway-alias-service.yaml')]
apply_k = next(i for i, c in enumerate(calls) if c.startswith('apply -k '))
ready = next(i for i, c in enumerate(calls) if c.startswith('rollout status deployment/battlefield-ai-gateway '))
retire = next(i for i, c in enumerate(calls) if c.startswith('delete deployment/battlefield-mcp networkpolicy/battlefield-mcp-agent-only '))
if legacy:
    assert len(alias) == 1 and ready < alias[0] < retire, calls
else:
    assert len(alias) == 2 and apply_k < alias[0] < ready < alias[1] < retire, calls
CHECK
done

# An unready replacement leaves the alias on the legacy pods and keeps the legacy
# Deployment running.
: >"${test_dir}/app-calls"
set +e
(
  set -e
  deployment_components_select application deployment
  namespace=battlefield
  rollout_timeout=30s
  force_restart=0
  image_tag=test
  current_backend_image=""
  runtime_dir="${test_dir}"
  rollout_overlays=""
  declare -A previous_revisions=()
  cluster_deploy_kube() {
    printf '%s\n' "$*" >>"${test_dir}/app-calls"
    [[ "$1 $2" != 'get deployment/battlefield-mcp' ]] || printf 'deployment.apps/battlefield-mcp\n'
    [[ "$1 $2" != 'rollout status' || "$3" != deployment/battlefield-ai-gateway ]]
  }
  cluster_deploy_application >/dev/null 2>&1
)
status=$?
set -e
if [[ "${status}" == 0 ]] || grep -Eq 'ai-gateway-alias-service.yaml|^delete deployment/battlefield-mcp' "${test_dir}/app-calls"; then
  echo 'An unready AI gateway rollout must not route the alias or retire the legacy gateway.' >&2
  exit 1
fi

# A failed legacy lookup is not proof of absence: abort before routing anything.
: >"${test_dir}/app-calls"
set +e
(
  set -e
  deployment_components_select application deployment
  namespace=battlefield
  rollout_timeout=30s
  force_restart=0
  image_tag=test
  current_backend_image=""
  runtime_dir="${test_dir}"
  rollout_overlays=""
  declare -A previous_revisions=()
  cluster_deploy_kube() {
    printf '%s\n' "$*" >>"${test_dir}/app-calls"
    [[ "$1 $2" != 'get deployment/battlefield-mcp' ]]
  }
  cluster_deploy_application >/dev/null 2>&1
)
status=$?
set -e
if [[ "${status}" == 0 ]] || grep -Eq 'ai-gateway-alias-service.yaml|^delete deployment/battlefield-mcp|^rollout status' "${test_dir}/app-calls"; then
  echo 'A failed legacy gateway lookup must abort before routing the alias.' >&2
  exit 1
fi

echo "Kind deployment staging, rendering, and rollout checks passed."

# Keep startup convergence regressions in the Jenkins deployment-check suite.
bash "${project_dir}/scripts/test/test-prometheus-smoke.sh"
