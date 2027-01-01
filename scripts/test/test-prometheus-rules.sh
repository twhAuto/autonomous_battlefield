#!/usr/bin/env bash
# Checks the application's monitoring files: every listed file exists and reaches its ConfigMap,
# the dashboards are valid JSON, and the Prometheus rules pass their promtool unit tests.
set -Eeuo pipefail
project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/ci/tool-versions.env"
monitoring_dir="${project_dir}/infra/deploy/base/application-monitoring"

work_dir="$(mktemp -d "${TMPDIR:-/tmp}/bf-monitoring-XXXXXX")"
trap 'rm -rf -- "${work_dir}"' EXIT
# A component renders only beside the ConfigMaps it merges into; the infra repository has the real ones.
cp -R "${monitoring_dir}" "${work_dir}/component"
cat >"${work_dir}/kustomization.yaml" <<'YAML'
configMapGenerator:
  - {name: battlefield-prometheus-config, namespace: battlefield, literals: [base=]}
  - {name: battlefield-grafana-dashboards, namespace: battlefield, literals: [base=]}
components: [component]
YAML
rendered="$(kubectl kustomize "${work_dir}")"
for file in "${monitoring_dir}"/*.yml "${monitoring_dir}"/*.json; do
  grep -q "^  $(basename "${file}"): " <<<"${rendered}" || {
    echo "$(basename "${file}") is not in the rendered monitoring ConfigMaps." >&2
    exit 1
  }
done
for dashboard in "${monitoring_dir}"/*.json; do python3 -m json.tool "${dashboard}" >/dev/null; done

alerts="$(grep -c '^ *- alert: ' "${monitoring_dir}/alerts.yml" || true)"
runbooks="$(grep -cE '^ *runbook_url: https://\S+/incident-runbooks\.md#[a-z0-9-]+$' "${monitoring_dir}/alerts.yml" || true)"
[[ "${alerts}" == "${runbooks}" ]] || {
  echo "alerts.yml has ${alerts} alerts but ${runbooks} links to a runbook section." >&2
  exit 1
}

docker run --rm --user "$(id -u):$(id -g)" --entrypoint promtool \
  -v "${project_dir}:/work:ro" --workdir /work/scripts/test \
  "${PROMETHEUS_IMAGE}" test rules prometheus-rules.test.yml
