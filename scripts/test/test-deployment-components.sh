#!/usr/bin/env bash
# Checks which parts of the system a DEPLOY_COMPONENTS list selects.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/lib/deployment-components.sh
source "${project_dir}/scripts/lib/deployment-components.sh"

deployment_components_select "backend" test
if ! deployment_component_selected backend \
  || ! deployment_component_selected migration \
  || ! deployment_component_selected application \
  || deployment_component_selected frontend; then
  echo "Backend selection did not include the expected deployment dependencies." >&2
  exit 1
fi

deployment_components_select "frontend,observability" test
if ! deployment_component_selected frontend \
  || ! deployment_component_selected application \
  || ! deployment_component_selected observability \
  || deployment_component_selected backend; then
  echo "Frontend and observability selection did not produce the expected components." >&2
  exit 1
fi

for invalid in unknown '' , backend, ,frontend backend,,frontend 'backend frontend' $'backend\nfrontend' all,frontend; do
  if deployment_components_select "${invalid}" test 2>/dev/null; then
    echo "Invalid component selection unexpectedly succeeded: ${invalid}" >&2
    exit 1
  fi
done

deployment_components_select all test
for component in "${DEPLOYMENT_COMPONENT_ORDER[@]}"; do
  deployment_component_selected "${component}"
done
deployment_components_select none test
if deployment_components_any_selected; then
  echo "Selecting none retained previous components." >&2
  exit 1
fi

echo "Deployment component selection tests passed."
