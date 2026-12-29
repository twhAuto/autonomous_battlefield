#!/usr/bin/env bash
# Checks the game on the registered local cluster through its gateway: the page loads, the
# administrator can sign in, and the API answers a request that needs the database.

set -Eeuo pipefail
umask 077

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/dev/local-cluster.sh"
local_cluster_load
local_cluster_verify

cookies="$(mktemp)"
trap 'rm -f -- "${cookies}"' EXIT

# curl repeats a request only while the gateway has no healthy pod to send it to.
request() {
  curl --fail --silent --show-error --noproxy '*' --max-time 5 --retry 30 --retry-delay 1 --retry-connrefused \
    --cookie "${cookies}" --output /dev/null "$@"
}

for component in api engine agent ai-gateway frontend; do
  kube rollout status "deployment/battlefield-${component}" --timeout=120s >/dev/null
done
echo 'Application pods: ready'

request "${TARGET_URL}/livez"
echo 'Page: OK'

# The login leaves the cluster only through this pipe. It is empty when sign-in is turned off.
login="$(kube get secret battlefield-auth -o json | node -e '
  const {data} = JSON.parse(require("fs").readFileSync(0, "utf8"));
  const value = name => Buffer.from(data[name] || "", "base64").toString("utf8");
  if (value("BATTLEFIELD_AUTH_MODE") !== "disabled-development") {
    process.stdout.write(JSON.stringify({username: value("BATTLEFIELD_ADMIN_USERNAME"), password: value("BATTLEFIELD_ADMIN_PASSWORD")}));
  }')"
if [[ -n "${login}" ]]; then
  request --cookie-jar "${cookies}" --header 'Content-Type: application/json' --data-binary @- "${TARGET_URL}/v1/auth/login" <<<"${login}"
  echo 'Administrator sign-in: OK'
fi

request "${TARGET_URL}/v1/admin/model-access"
echo 'API: OK'
