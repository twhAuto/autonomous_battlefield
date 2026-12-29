#!/usr/bin/env bash
# Runs the ZAP baseline scan in a container against the page of the registered local cluster
# and writes its reports to artifacts/security/zap.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/dev/local-cluster.sh"
local_cluster_load
local_cluster_verify
# shellcheck source=../ci/tool-versions.env
source "${project_dir}/scripts/ci/tool-versions.env"
report_dir="${project_dir}/artifacts/security/zap"
mkdir -p "${report_dir}"

# The gateway is published on this computer's loopback address, not on the Docker bridge.
docker run --rm --network host --add-host battlefield.localhost:127.0.0.1 \
  --user "$(id -u):$(id -g)" \
  -e HOME=/tmp -e JAVA_TOOL_OPTIONS=-Duser.home=/tmp --workdir /tmp \
  -v "${report_dir}:/zap/wrk:rw" \
  "${ZAP_IMAGE}" zap-baseline.py \
  -t "${TARGET_URL}" \
  -J zap-report.json -w zap-report.md -r zap-report.html \
  -m "${ZAP_SPIDER_MINUTES:-2}" -I
