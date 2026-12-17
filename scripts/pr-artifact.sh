#!/usr/bin/env bash
# Publish a status report as a pull request artifact (the PR's Artifacts tab).
#
#   scripts/pr-artifact.sh <pr-number> [name]     # default name: status
#   scripts/pr-artifact.sh --print                # write the report to stdout only
#
# The report is built from what the repository already tracks: the plan in
# beads (per-slice progress, open work) and the compatibility replay results.
# Publishing under the same name updates the artifact, so run it after each push.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

report() {
  local results=dist/compat-results.json
  COMPAT_RESULTS="$PWD/$results" go test ./internal/compat -run TestCompatReplay >/dev/null
  bd list --all --limit 0 --json | python3 -I scripts/pr_artifact.py "$results" "$(git rev-parse HEAD)"
}

if [ "${1:-}" = "--print" ]; then
  report
  exit 0
fi

pr=${1:?usage: scripts/pr-artifact.sh <pr-number> [name]}
name=${2:-status}
repo=$(git remote get-url origin | sed -E 's#^.*[:/]([^/]+/[^/]+)$#\1#; s#\.git$##')
body=$(mktemp)
trap 'rm -f "$body"' EXIT
report >"$body"

gh api -X PUT "repos/$repo/pulls/$pr/artifacts/$name" \
  -F body=@"$body" -f commit_oid="$(git rev-parse HEAD)" \
  --jq '"published artifact \(.name) (#\(.number)) for commit \(.commit_oid // "unknown")"'
