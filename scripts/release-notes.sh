#!/usr/bin/env bash
# Print the CHANGELOG.md section of one release, for the GitHub release body.
#
#   scripts/release-notes.sh v0.1.0 [CHANGELOG.md]
#
# Cocogitto writes one section per version, headed `## [vX.Y.Z](compare-url) - date`
# and closed by a `- - -` separator. The notes are that section's body, from the
# line after the heading to the line before the separator. A tag with no section,
# or an empty one, is an error: a release must not ship with blank notes because
# `cog bump` was skipped or the changelog was edited by hand.
set -euo pipefail

tag="${1:?usage: release-notes.sh <tag> [changelog]}"
changelog="${2:-CHANGELOG.md}"

notes="$(awk -v tag="$tag" '
  index($0, "## [" tag "]") == 1 || $0 == "## " tag || index($0, "## " tag " ") == 1 { inside = 1; next }
  inside && ($0 == "- - -" || /^## /) { exit }
  inside { print }
' "$changelog")"

if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
  echo "release-notes: no section for $tag in $changelog (run cog bump to write it)" >&2
  exit 1
fi
printf '%s\n' "$notes"
