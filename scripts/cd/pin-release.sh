#!/usr/bin/env bash
# Opens the pull request that deploys one release by pinning it. The release is the
# reference a main build prints and archives in artifacts/release/reference.txt; an
# earlier one goes back to that release. The working tree is not touched.

set -Eeuo pipefail

if [[ "$#" -ne 1 || ! "$1" =~ ^[a-z0-9][a-z0-9._:/-]*:([0-9a-f]{40})@sha256:[0-9a-f]{64}$ ]]; then
  echo "Usage: $0 <repository>:<revision>@sha256:<digest>" >&2
  exit 1
fi
reference="$1"
revision="${BASH_REMATCH[1]}"

git fetch --quiet origin main release
if ! git merge-base --is-ancestor "${revision}" origin/main; then
  echo "${revision} is not in the history of main." >&2
  exit 1
fi
current="$(git show origin/release:release)"
if [[ "${current}" == "${reference}" ]]; then
  echo "Production is already pinned to this release."
  exit 0
fi
current_revision="${current%@*}"
current_revision="${current_revision##*:}"

if git merge-base --is-ancestor "${current_revision}" "${revision}"; then
  action="Release"
  summary="Merged into \`main\` since the current pin:"
  changes="$(git log --first-parent --format='- %h %s' "${current_revision}..${revision}")"
else
  action="Go back to"
  summary="This removes from production:"
  changes="$(git log --first-parent --format='- %h %s' "${revision}..${current_revision}")"
fi

index="$(mktemp -d)"
trap 'rm -rf -- "${index}"' EXIT
export GIT_INDEX_FILE="${index}/index"
git read-tree origin/release
blob="$(printf '%s\n' "${reference}" | git hash-object -w --stdin)"
git update-index --add --cacheinfo "100644,${blob},release"
title="${action} ${revision:0:12}"
commit="$(git commit-tree "$(git write-tree)" -p origin/release -m "${title}")"
branch="pin/${revision:0:12}-$(date -u +%Y%m%d%H%M%S)"
git push --quiet origin "${commit}:refs/heads/${branch}"
gh pr create --base release --head "${branch}" --title "${title}" --body "Merging this deploys \`${revision}\` to production; the pin was \`${current_revision}\`.

${summary}

${changes:-- no merges}"
