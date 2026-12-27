#!/usr/bin/env bash
# Reports GHCR package versions alongside running image references to support retention
# review; it does not delete registry versions.

set -Eeuo pipefail
project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${project_dir}/scripts/lib/deployment-environment.sh"
battlefield_env_preflight

owner="${GHCR_OWNER:-twh09}"
report_dir="${REPORT_DIR:-${project_dir}/artifacts/retention}"

for command in gh kubectl; do
  command -v "${command}" >/dev/null || { echo "Missing command: ${command}" >&2; exit 1; }
done
: "${GH_TOKEN:?GH_TOKEN with read:packages is required}"

# Stage beside the report so publication is a rename on the same filesystem, and
# serialize runs that share a destination.
report_parent="$(dirname -- "${report_dir}")"
mkdir -p -- "${report_parent}"
exec 9>>"${report_parent}/.retention.lock"
if ! flock -n 9; then
  echo "Another retention report run is using ${report_parent}." >&2
  exit 1
fi
staging="$(mktemp -d "${report_parent}/.retention-staging.XXXXXX")"
retired="${staging/.retention-staging./.retention-retired.}"
# The previous report is deleted only after a successful swap; otherwise keep it.
cleanup() {
  rm -rf -- "${staging}"
  if [[ -e "${retired}" ]]; then
    echo "Previous retention report kept at ${retired}." >&2
  fi
}
trap cleanup EXIT
protected_file="${staging}/protected-digests.txt"
# Collect all inputs before publishing; failed reads must preserve the last report.
kubectl --context "${KUBERNETES_CONTEXT:-kind-battlefield}" get deployments \
  --namespace "${KUBERNETES_NAMESPACE:-battlefield}" \
  -o jsonpath='{range .items[*].spec.template.spec.containers[*]}{.image}{"\n"}{end}' | \
  sed -n 's/.*@\(sha256:[0-9a-f]\{64\}\).*/\1/p' >"${protected_file}"
if [[ ! -s "${protected_file}" ]]; then
  echo "Retention inventory incomplete: no digest-pinned running images found; previous report preserved." >&2
  exit 1
fi
# The cluster runs one more image, outside the application, to test its registry login.
python3 -c 'import runpy, sys; print(runpy.run_path(sys.argv[1])["PRIVATE_IMAGE"].split("@")[1])' \
  "${project_dir}/scripts/infra/k3s-config.py" >>"${protected_file}"
rollback_file="${project_dir}/artifacts/deployment/rollback-images.env"
if [[ -f "${rollback_file}" ]]; then
  sed -n 's/.*@\(sha256:[0-9a-f]\{64\}\).*/\1/p' "${rollback_file}" >>"${protected_file}"
fi
sort -u -o "${protected_file}" "${protected_file}"

for package in autonomous-battlefield-backend autonomous-battlefield-frontend autonomous-battlefield-release; do
  gh api --paginate \
    -H 'Accept: application/vnd.github+json' \
    "/users/${owner}/packages/container/${package}/versions?per_page=100" \
    >"${staging}/${package}-versions.json"
done

cat >"${staging}/README.txt" <<EOF
REPORT ONLY — no package versions were deleted.
Generated: $(date -u +%FT%TZ)
Minimum retention: 90 days or last 20 successful main builds, whichever is greater.
Never delete a digest listed in protected-digests.txt, a release, an incident/legal hold,
or any subject whose signature/attestation referrers have not been inventoried.
EOF

# Swap the complete staged directory into place, so the destination never holds a
# mix of old and new files. It is briefly absent between the two renames.
if [[ -e "${report_dir}" ]]; then
  mv -T -- "${report_dir}" "${retired}"
fi
if mv -T -- "${staging}" "${report_dir}"; then
  rm -rf -- "${retired}"
  exit 0
fi
if [[ -e "${retired}" ]] && mv -T -- "${retired}" "${report_dir}"; then
  echo "Could not publish the retention report; previous report restored." >&2
else
  echo "Could not publish the retention report." >&2
fi
exit 1
