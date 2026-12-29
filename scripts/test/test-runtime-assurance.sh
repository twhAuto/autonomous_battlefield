#!/usr/bin/env bash
# Checks the k6 and ZAP launchers in an isolated workspace, including paths with spaces and
# forwarded configuration, and the k6 smoke scenario itself.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
test_dir="$(mktemp -d "${TMPDIR:-/tmp}/battlefield-assurance-test.XXXXXX")"
trap 'rm -rf -- "${test_dir}"' EXIT

# Exercise the real launchers in an isolated workspace, including paths with spaces.
fixture="${test_dir}/project with spaces"
mkdir -p "${fixture}/scripts/"{perf,security,ci,dev} "${fixture}/backend/test/performance" "${test_dir}/bin"
cp "${project_dir}/scripts/perf/run-k6.sh" "${fixture}/scripts/perf/"
cp "${project_dir}/scripts/security/zap-baseline.sh" "${fixture}/scripts/security/"
cp "${project_dir}/scripts/ci/tool-versions.env" "${fixture}/scripts/ci/"
cat >"${fixture}/scripts/dev/local-cluster.sh" <<'STUB'
local_cluster_load() { export TARGET_URL=http://battlefield.localhost:8888; }
local_cluster_verify() { :; }
STUB
touch "${fixture}/backend/test/performance/k6-smoke.js" "${fixture}/backend/test/performance/custom scenario.js"

cat >"${test_dir}/bin/docker" <<'STUB'
#!/usr/bin/env node
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const args = process.argv.slice(2);
const value = (flag) => args[args.indexOf(flag) + 1];
const values = (flag) => args.flatMap((arg, i) => arg === flag ? [args[i + 1]] : []);
const expected = (name, fallback) => process.env[name] || fallback;
assert.deepEqual(args.slice(0, 2), ['run', '--rm']);
assert.equal(value('--network'), 'host');
assert.equal(value('--add-host'), 'battlefield.localhost:127.0.0.1');
assert.equal(value('--user'), `${process.getuid()}:${process.getgid()}`);
const env = Object.fromEntries(values('-e').map((item) => {
  const separator = item.indexOf('=');
  return separator < 0 ? [item, process.env[item] || ''] : [item.slice(0, separator), item.slice(separator + 1)];
}));
const mounts = values('-v');
let reportDir, reports;
if ('TARGET_URL' in env) {
  assert.equal(env.TARGET_URL, 'http://battlefield.localhost:8888');
  for (const name of ['ADMIN_USERNAME', 'ADMIN_PASSWORD', 'K6_BATTLES', 'K6_BATTLE_TICKS']) assert.equal(env[name], expected(name, ''));
  // The password is passed by name, not as an argument that other users can see.
  if (process.env.ADMIN_PASSWORD) assert.ok(!args.some((arg) => arg.includes(process.env.ADMIN_PASSWORD)));
  // k6 rejects duration combined with stages.
  if (process.env.K6_STAGES) {
    assert.equal(env.K6_STAGES, process.env.K6_STAGES);
    assert.ok(!('K6_VUS' in env) && !('K6_DURATION' in env));
  } else {
    assert.equal(env.K6_VUS, expected('K6_VUS', '3'));
    assert.equal(env.K6_DURATION, expected('K6_DURATION', '30s'));
    assert.ok(!('K6_STAGES' in env));
  }
  assert.ok(args.includes('--summary-export=/reports/k6-summary.json'));
  assert.equal(args.at(-1), '/work/' + expected('EXPECTED_SCENARIO', 'backend/test/performance/k6-smoke.js'));
  reportDir = mounts.find((m) => m.endsWith(':/reports')).slice(0, -':/reports'.length);
  reports = ['k6-summary.json'];
} else {
  assert.equal(value('-t'), 'http://battlefield.localhost:8888');
  assert.equal(value('-m'), expected('ZAP_SPIDER_MINUTES', '2'));
  assert.equal(env.HOME, '/tmp');
  assert.equal(env.JAVA_TOOL_OPTIONS, '-Duser.home=/tmp');
  assert.equal(value('--workdir'), '/tmp');
  assert.ok(args.includes('-I'));
  reportDir = mounts.find((m) => m.endsWith(':/zap/wrk:rw')).slice(0, -':/zap/wrk:rw'.length);
  reports = ['-J', '-w', '-r'].map(value);
}
for (const report of reports) fs.writeFileSync(path.join(reportDir, report), 'test report\n');
process.exit(Number(expected('SCANNER_EXIT', '0')));
STUB
chmod +x "${test_dir}/bin/docker"
export PATH="${test_dir}/bin:${PATH}"
unset K6_VUS K6_DURATION K6_STAGES K6_BATTLES K6_BATTLE_TICKS ADMIN_USERNAME ADMIN_PASSWORD ZAP_SPIDER_MINUTES SCANNER_EXIT EXPECTED_SCENARIO

bash "${fixture}/scripts/perf/run-k6.sh"
bash "${fixture}/scripts/security/zap-baseline.sh"
[[ -s "${fixture}/artifacts/performance/k6-summary.json" ]]
for report in json md html; do
  [[ -s "${fixture}/artifacts/security/zap/zap-report.${report}" ]]
done
K6_VUS=5 K6_DURATION=2s K6_BATTLES=1 K6_BATTLE_TICKS=90 \
  ADMIN_USERNAME=test ADMIN_PASSWORD='dummy password' \
  EXPECTED_SCENARIO='backend/test/performance/custom scenario.js' \
  bash "${fixture}/scripts/perf/run-k6.sh" 'backend/test/performance/custom scenario.js'
K6_STAGES=10s:5,10s:0 K6_DURATION=2s bash "${fixture}/scripts/perf/run-k6.sh"
ZAP_SPIDER_MINUTES=1 bash "${fixture}/scripts/security/zap-baseline.sh"

for script in perf/run-k6 security/zap-baseline; do
  status=0
  SCANNER_EXIT=23 bash "${fixture}/scripts/${script}.sh" || status=$?
  [[ "${status}" == 23 ]] || { echo "Scanner failure was lost: ${script}" >&2; exit 1; }
done

status=0
bash "${fixture}/scripts/perf/run-k6.sh" missing.js 2>"${test_dir}/error" || status=$?
[[ "${status}" == 1 ]]
grep -q 'k6 test not found: missing.js' "${test_dir}/error"
# Exercise the real k6 scenario with HTTP doubles without requiring k6 locally.
node --input-type=module - "${project_dir}/backend/test/performance/k6-smoke.js" <<'JS'
import fs from 'node:fs';
import vm from 'node:vm';
import assert from 'node:assert/strict';
let status = 204;
let cookies = {session: [{value: 'test-session'}]};
const requests = [];
const source = fs.readFileSync(process.argv[2], 'utf8')
  .replace(/^import .*;$/gm, '')
  .replace('export default function', 'function iteration')
  .replaceAll('export ', '');
function scenario(env) {
  const context = vm.createContext({
    __ENV: env,
    open: () => JSON.stringify({client_id:'test-id',client_secret:'test-secret',origin:'https://play.example.com'}),
    http: {post: () => ({status, cookies}), get: (url, params) => {
      requests.push({url, params}); return {status:200};
    }},
    check: (r, checks) => Object.values(checks).every(fn => fn(r)),
    sleep: () => {}, fail: message => {throw new Error(message);},
  });
  vm.runInContext(source, context);
  return context;
}
const context = scenario({ADMIN_USERNAME:'test', ADMIN_PASSWORD:'test'});
vm.runInContext('iteration(setup())', context);
assert.deepEqual(requests.map(r => r.params.cookies.session), ['test-session','test-session']);
status = 401;
assert.throws(() => vm.runInContext('setup()', context), /Login failed with HTTP 401/);
requests.length = 0;
const service = scenario({BATTLEFIELD_K6_SERVICE_FILE:'/run/credential.json', TARGET_URL:'https://play.example.com'});
vm.runInContext('iteration(setup())', service);
assert.equal(requests.length, 2);
for (const {url, params} of requests) {
  assert.ok(url.startsWith('https://play.example.com/'));
  assert.equal(params.headers['CF-Access-Client-Id'], 'test-id');
  assert.equal(params.headers['CF-Access-Client-Secret'], 'test-secret');
  assert.equal(params.redirects, 0);
  assert.equal(params.headers['Cf-Access-Jwt-Assertion'], undefined);
}
const wrongTarget = scenario({BATTLEFIELD_K6_SERVICE_FILE:'/run/credential.json', TARGET_URL:'https://attacker.invalid'});
assert.throws(() => vm.runInContext('setup()', wrongTarget), /destination mismatch/);
status = 204; cookies = {};
assert.throws(() => vm.runInContext('setup()', context), /no session cookies/);
JS
echo 'Runtime assurance launcher checks passed.'
