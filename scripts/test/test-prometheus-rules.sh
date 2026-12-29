#!/usr/bin/env bash
# Runs promtool unit tests for the Prometheus SLI rules.
set -Eeuo pipefail
project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/ci/tool-versions.env"

docker run --rm --user "$(id -u):$(id -g)" --entrypoint promtool \
  -v "${project_dir}:/work:ro" --workdir /work/scripts/test \
  "${PROMETHEUS_IMAGE}" test rules prometheus-rules.test.yml
