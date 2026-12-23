#!/bin/bash
# Self-test of .beads/hooks/commit-msg in a throwaway repository: a message CI's commit
# check refuses is refused when the commit is made, and a merge commit passes. Only that
# hook is installed there, not the ones bd manages.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd -P)"
# Without cog the hook lets every message through, and this test would blame the hook.
command -v cog >/dev/null || { echo "commit-msg_test.sh: cog is not on PATH (mise install)" >&2; exit 1; }
unset GIT_DIR GIT_WORK_TREE GIT_COMMON_DIR GIT_INDEX_FILE
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
git init -q -b main "$tmp/repo"
cd "$tmp/repo"
cp "$root/.beads/hooks/commit-msg" .git/hooks/commit-msg
cp "$root/cog.toml" .

# One file a branch, so that the merge below has no conflict.
commit() {
  f="$(git branch --show-current)"
  echo "$1" >>"$f" && git add "$f" && git commit -q -m "$1" 2>/dev/null
}
accepted() {
  commit "$1" || { echo "FAIL refused: $1" >&2; exit 1; }
  echo "ok   accepted: $1"
}
refused() {
  if commit "$1"; then
    echo "FAIL accepted: $1" >&2
    exit 1
  fi
  echo "ok   refused: $1"
}

accepted 'feat: first'
refused 'Revert "feat: first"'
refused 'some words'
accepted 'revert: feat: first'
git checkout -q -b side
accepted 'docs: on a side branch'
git checkout -q main
accepted 'test: on main'
git merge -q --no-ff --no-edit side 2>/dev/null || { echo 'FAIL refused: a merge commit' >&2; exit 1; }
echo 'ok   accepted: a merge commit'
[ "$(git log --oneline | wc -l)" = 5 ] || { echo 'FAIL: not the five commits expected' >&2; exit 1; }
