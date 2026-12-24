#!/usr/bin/env bash
# Prints why each API pod recently rejected credentials or could not load Cloudflare's
# signing keys, before a rollback replaces the pods and their logs. Only fixed reason
# codes, counts and times are printed, never other log fields. Unreadable logs are
# reported without failing, so they never stop a rollback.

set -Eeuo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/lib/deployment-environment.sh"
battlefield_env_preflight

since="${AUTH_FAILURE_SINCE:-15m}"

echo "API authentication failures in the last ${since}:"
if ! timeout 60 kubectl --context "${KUBERNETES_CONTEXT}" logs \
  --namespace "${KUBERNETES_NAMESPACE}" \
  --selector app.kubernetes.io/component=api \
  --container api \
  --since="${since}" \
  --tail=5000 \
  --prefix=true \
  --max-log-requests=20 \
  --request-timeout=20s |
  python3 -c '
import collections, json, re, sys

code = re.compile(r"[a-z0-9_]{1,64}")
line_format = re.compile(r"\[pod/([a-z0-9.-]+)/api\] (\{.*\})\s*")
clock = re.compile(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d")
counts, last = collections.Counter(), {}
for line in sys.stdin:
    match = line_format.fullmatch(line)
    if not match:
        continue
    try:
        event = json.loads(match[2])
    except ValueError:
        continue
    reason = event.get("auth_failure")
    if event.get("event") == "access_keys_load_failed":
        reason = event.get("reason")
    if not isinstance(reason, str) or not code.fullmatch(reason):
        continue
    key = (match[1], reason)
    counts[key] += 1
    seen = clock.match(str(event.get("time")))
    last[key] = seen[0] if seen else "unknown"
for (pod, reason), count in sorted(counts.items()):
    print(f"  {pod}: {reason} x{count}, last at {last[pod, reason]}")
if not counts:
    print("  none recorded")
'; then
  echo 'API logs could not be read, so the reasons may be incomplete.' >&2
fi
