#!/usr/bin/env bash
# Checks that run-e2e.sh gives the browser tests only a loopback interface, passes on
# arguments and the exit status, and refuses to run without isolation.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
test_dir="$(mktemp -d "${TMPDIR:-/tmp}/battlefield-e2e-runner-test.XXXXXX")"
cleanup() { rm -rf -- "${test_dir}"; }
trap cleanup EXIT

mkdir -p "${test_dir}/bin"
# Stub npm: records its arguments and the interfaces it can see, then exits as told.
cat >"${test_dir}/bin/npm" <<'STUB'
#!/bin/bash
printf '%s\n' "$*" >"${NPM_CALL}"
while IFS=: read -r name rest; do
  [[ -z "${rest}" ]] || printf '%s\n' "${name// /}"
done </proc/net/dev >"${NPM_CALL}.interfaces"
exit "${NPM_STATUS:-0}"
STUB
chmod +x "${test_dir}/bin/npm"
export NPM_CALL="${test_dir}/call"

status=0
PATH="${test_dir}/bin" "${BASH}" "${project_dir}/scripts/test/run-e2e.sh" 2>/dev/null || status=$?
[[ "${status}" == 2 && ! -e "${NPM_CALL}" ]] || { echo "a missing bwrap must stop the run (status ${status})" >&2; exit 1; }

if ! command -v bwrap >/dev/null; then
  [[ -z "${CI:-}" ]] || { echo "CI needs bubblewrap (bwrap) for the browser tests" >&2; exit 1; }
  echo "e2e runner isolation not checked: bubblewrap (bwrap) is not installed"
  exit 0
fi

status=0
NPM_STATUS=7 PATH="${test_dir}/bin:${PATH}" "${project_dir}/scripts/test/run-e2e.sh" --grep 'two words' || status=$?
[[ "${status}" == 7 ]] || { echo "the test status must be passed on, got ${status}" >&2; exit 1; }
[[ "$(<"${NPM_CALL}")" == 'run test:e2e -- --grep two words' ]] || { echo "arguments not passed on: $(<"${NPM_CALL}")" >&2; exit 1; }
[[ "$(<"${NPM_CALL}.interfaces")" == lo ]] || { echo "the tests must see only loopback, saw: $(tr '\n' ' ' <"${NPM_CALL}.interfaces")" >&2; exit 1; }

echo "e2e runner tests passed"
