#!/usr/bin/env bash
# Shared pre-merge and main deployment regression gate; external mutations use doubles.
set -Eeuo pipefail
project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
for suite in runtime-assurance security-launchers registry-auth image-metadata e2e-runner host-load prometheus-rules failure-drills; do
  bash "${project_dir}/scripts/test/test-${suite}.sh"
done
for suite in jenkins-pipelines base-image-pins base-image-drift dev-environment image-signing image-reuse release-file zap-scan cross-review cli-agent ai-policy database-harness ai-manifest doc-links file-layers; do
  python3 "${project_dir}/scripts/test/test-${suite}.py"
done
python3 "${project_dir}/scripts/dev/shared-files.py" check
node --test "${project_dir}/scripts/test/application-rules.test.cjs"
# These checks use PyYAML from the pinned Ansible environment.
tools_python="$("${project_dir}/scripts/infra/server.sh" tools)/python"
"${tools_python}" "${project_dir}/scripts/test/test-container-ports.py"
"${tools_python}" "${project_dir}/scripts/test/test-deployed-settings.py"

bash "${project_dir}/scripts/test/test-infra.sh"
