#!/usr/bin/env bash
# Checks the scripts, pipelines, manifests and docs of this repository without a cluster or a
# registry; command doubles stand in for them. Pull requests and main builds run it.
set -Eeuo pipefail
project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
python3 -c 'import yaml' || { echo 'Install PyYAML first (Ubuntu package python3-yaml).' >&2; exit 1; }
for suite in runtime-assurance security-launchers registry-auth image-metadata e2e-runner host-load prometheus-rules failure-drills; do
  bash "${project_dir}/scripts/test/test-${suite}.sh"
done
for suite in jenkins-pipelines base-image-pins base-image-drift dev-environment image-signing image-reuse release-file cross-review cli-agent database-harness ai-manifest container-ports deployed-settings doc-links file-layers; do
  python3 "${project_dir}/scripts/test/test-${suite}.py"
done
python3 "${project_dir}/scripts/dev/shared-files.py" check
node --test "${project_dir}/scripts/test/application-rules.test.cjs" "${project_dir}/scripts/test/local-settings.test.cjs"
