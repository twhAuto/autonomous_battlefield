#!/usr/bin/env bash
# Runs a k6 scenario in a container against the registered local cluster and writes its
# summary to artifacts/performance.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/dev/local-cluster.sh"
local_cluster_load
local_cluster_verify
# shellcheck source=../ci/tool-versions.env
source "${project_dir}/scripts/ci/tool-versions.env"
test_file="${1:-backend/test/performance/k6-smoke.js}"
report_dir="${project_dir}/artifacts/performance"
mkdir -p "${report_dir}"

if [[ ! -f "${project_dir}/${test_file}" ]]; then
  echo "k6 test not found: ${test_file}" >&2
  exit 1
fi

# k6 rejects duration combined with stages, so a ramp replaces the fixed VU count.
if [[ -n "${K6_STAGES:-}" ]]; then
  load_shape=(-e K6_STAGES)
else
  load_shape=(-e K6_VUS="${K6_VUS:-3}" -e K6_DURATION="${K6_DURATION:-30s}")
fi

# The gateway is published on this computer's loopback address, not on the Docker bridge.
docker run --rm --network host --add-host battlefield.localhost:127.0.0.1 \
  --user "$(id -u):$(id -g)" \
  -e TARGET_URL "${load_shape[@]}" -e K6_BATTLES -e K6_BATTLE_TICKS -e ADMIN_USERNAME -e ADMIN_PASSWORD \
  -v "${project_dir}:/work:ro" -v "${report_dir}:/reports" \
  "${K6_IMAGE}" run --summary-export=/reports/k6-summary.json "/work/${test_file}"
