#!/bin/bash
# Self-test of tools/oracle/fetch and tools/oracle/retry: a local repository stands for
# GitLab, and a git that refuses its first fetches for a busy gitlab.com. No network.
set -euo pipefail

oracle="$(cd "$(dirname "$0")/.." && pwd -P)"
unset GIT_DIR GIT_WORK_TREE GIT_COMMON_DIR GIT_INDEX_FILE
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
fail() { echo "FAIL $1" >&2; exit 1; }

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
up="$tmp/up"
git init -q "$up"
git -C "$up" config uploadpack.allowFilter true
git -C "$up" config uploadpack.allowAnySHA1InWant true
mkdir -p "$up/lib" "$up/db/other" "$up/doc"
for f in lib/a.rb db/structure.sql db/other/b.rb doc/c.md; do echo "$f" >"$up/$f"; done
commit() {
  git -C "$up" add .
  git -C "$up" -c user.name=t -c user.email=t@t -c commit.gpgsign=false commit -q --allow-empty -m "$1"
  git -C "$up" rev-parse HEAD
}
commit first >/dev/null
pinned="$(commit pinned)"
commit later >/dev/null

mkdir -p "$tmp/root/tools/oracle/lib" "$tmp/bin"
cp "$oracle/fetch" "$oracle/retry" "$tmp/root/tools/oracle/"
echo "git_file('db/structure.sql'); git_file('app/gone.rb')" >"$tmp/root/tools/oracle/lib/x.rb"
echo "commit: $pinned" >"$tmp/root/gitlab-pin.yaml"

# Refuses the first $BUSY fetches; each is a line of $tmp/calls.
real="$(command -v git)"
cat >"$tmp/bin/git" <<SH
#!/bin/sh
case " \$* " in
*" fetch "*)
  echo x >>"$tmp/calls"
  [ "\$(wc -l <"$tmp/calls")" -gt "\$BUSY" ] || { echo 'fatal: remote error: busy' >&2; exit 128; }
  ;;
esac
exec "$real" "\$@"
SH
chmod +x "$tmp/bin/git"
export RETRY_WAITS="0 0" GITLAB_REPO="file://$up"
fetch() { rm -f "$tmp/calls"; BUSY="$1" GITLAB_DIR="$2" PATH="$tmp/bin:$PATH" "$tmp/root/tools/oracle/fetch" 2>"$tmp/err"; }

fetch 2 "$tmp/a" || fail "two refusals and an answer: $(cat "$tmp/err")"
[ "$(git -C "$tmp/a" rev-parse HEAD)" = "$pinned" ] || fail 'not at the pin'
[ "$(git -C "$tmp/a" rev-list --count HEAD)" = 1 ] || fail 'fetched more than the pinned commit'
[ -f "$tmp/a/lib/a.rb" ] || fail 'lib/ is not checked out'
[ ! -e "$tmp/a/doc" ] || fail 'doc/ is checked out'
echo 'ok   fetched on the third try'

mv "$up" "$up.away"
[ "$(git -C "$tmp/a" show HEAD:db/structure.sql)" = db/structure.sql ] || fail 'a file the recorder names is not there offline'
fetch 9 "$tmp/a" || fail "a finished checkout: $(cat "$tmp/err")"
[ ! -e "$tmp/calls" ] || fail 'a finished checkout is fetched again'
mv "$up.away" "$up"
echo 'ok   a finished checkout needs no network'

if fetch 3 "$tmp/b"; then fail 'three refusals out of three tries pass'; fi
[ "$(wc -l <"$tmp/calls")" = 3 ] || fail 'not three tries'
fetch 0 "$tmp/b" || fail "a second run after a failed one: $(cat "$tmp/err")"
echo 'ok   fails after the last try, and can run again'

git -C "$tmp/a" -c user.name=t -c user.email=t@t -c commit.gpgsign=false commit -q --allow-empty -m other
if fetch 0 "$tmp/a"; then fail 'a checkout at another commit passes'; fi
grep -q 'not the pinned' "$tmp/err" || fail "another reason: $(cat "$tmp/err")"
mkdir "$tmp/c" && echo x >"$tmp/c/mine"
if fetch 0 "$tmp/c"; then fail 'a directory with other files passes'; fi
echo 'ok   refuses another commit and a directory with other files'
