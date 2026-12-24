#!/usr/bin/env bash
# Runs one browser test while network interfaces come and go beside it, first directly
# and then through run-e2e.sh. The direct run must lose requests to ERR_NETWORK_CHANGED,
# which shows that the disturbance works, and the isolated run must pass. It works in a
# private user and network namespace, so it needs no privileges and leaves the host's
# interfaces alone. Ubuntu's AppArmor default blocks such namespaces for unconfined
# programs; use a machine that allows them, such as WSL.
#
# Run from frontend/ after npm ci and npx playwright install chromium:
#   ../scripts/test/rehearse-e2e-network.sh

set -Eeuo pipefail

if [[ "${1:-}" != --inside ]]; then
  exec unshare --user --map-root-user --net "${BASH_SOURCE[0]}" --inside
fi

work_dir="$(mktemp -d "${TMPDIR:-/tmp}/battlefield-e2e-network.XXXXXX")"
ip link set lo up
while true; do
  ip link add rehearsal0 type veth peer name rehearsal1
  ip link set rehearsal0 up
  ip addr add 192.0.2.1/24 dev rehearsal0
  sleep 0.2
  ip link del rehearsal0
  sleep 0.2
done &
churn=$!
cleanup() {
  kill "${churn}" 2>/dev/null || true
  rm -rf -- "${work_dir}"
}
trap cleanup EXIT

test_args=(e2e/emblems.spec.ts --project=chromium --retries=0 --repeat-each=5 --reporter=line "--output=${work_dir}/results")

if CI=1 npm run test:e2e -- "${test_args[@]}" --max-failures=1 >"${work_dir}/direct.log" 2>&1; then
  echo "The direct run passed, so the rehearsal proves nothing. Try it again." >&2
  exit 1
fi
# The browser's network errors are in the failed test's trace.
for trace in "${work_dir}"/results/*/trace.zip; do
  python3 -m zipfile -e "${trace}" "${work_dir}/trace"
done
if ! grep -rqa ERR_NETWORK_CHANGED "${work_dir}/trace"; then
  tail -n 20 "${work_dir}/direct.log" >&2
  echo "The direct run failed for another reason than ERR_NETWORK_CHANGED." >&2
  exit 1
fi
echo "Direct run lost requests to ERR_NETWORK_CHANGED, as expected."

if ! CI=1 "$(dirname -- "${BASH_SOURCE[0]}")/run-e2e.sh" "${test_args[@]}" >"${work_dir}/isolated.log" 2>&1; then
  tail -n 40 "${work_dir}/isolated.log" >&2
  echo "The isolated run failed while interfaces changed beside it." >&2
  exit 1
fi
echo "Isolated run passed with the same disturbance."
