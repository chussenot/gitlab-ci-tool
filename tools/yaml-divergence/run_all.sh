#!/usr/bin/env bash
# Re-run the YAML differential experiment (Psych as GitLab invokes it vs Go YAML libraries).
# Requirements: ruby 3.3 with activesupport 8.0 + re2 gems, Go >= 1.24 (GOPROXY reachable),
# GitLab checkout at $GITLAB_SRC (required).
# Optional: PSYCH522_GEM_DIR=<dir where psych-5.2.2 was `gem install`ed> to also run Psych 5.2.2.
# Usage: bash run_all.sh        -> out/table.md, out/psych.jsonl, out/go.tsv, out/nodes/*
set -u
: "${GITLAB_SRC:?set GITLAB_SRC to a gitlab-org/gitlab checkout}"
HERE=$(cd "$(dirname "$0")" && pwd)
cd "$HERE"
mkdir -p out/nodes
ruby gen/gen_corpus.rb corpus >/dev/null
(cd go && go build -o ../out/yamlexp ./cmd/yamlexp) || exit 1
ruby -rtimeout ruby/run_psych.rb corpus > out/psych.jsonl 2> out/psych.err
if [ -n "${PSYCH522_GEM_DIR:-}" ]; then
  PSYCH_VERSION=5.2.2 GEM_PATH="$PSYCH522_GEM_DIR:$(gem env gempath)" ruby -rtimeout ruby/run_psych.rb corpus > out/psych522.jsonl 2> out/psych522.err
  diff out/psych.jsonl out/psych522.jsonl > out/psych512_vs_522.diff
fi
: > out/go.tsv
for f in corpus/*.yml; do
  name=$(basename "$f" .yml)
  for lib in v3 v4 goccy goccy-ordered; do
    flag=""; [ "$lib" != goccy-ordered ] && flag="-sorted"
    res=$( (ulimit -v 4000000; timeout 20 ./out/yamlexp -lib $lib -file "$f" $flag) 2>&1 | head -c 2000 | tr '\n\t' '  ')
    [ -z "$res" ] && res="<no output (timeout/OOM?)>"
    printf '%s\t%s\t%s\n' "$name" "$lib" "$res" >> out/go.tsv
  done
  for lib in v3node v4node goccyast; do
    (ulimit -v 4000000; timeout 20 ./out/yamlexp -lib $lib -file "$f") > "out/nodes/$name.$lib.txt" 2>&1 || true
  done
done
ruby -EUTF-8 ruby/make_table.rb out/psych.jsonl out/go.tsv > out/table.md
# Extra probes using the real GitLab code
MAX_YAML_SIZE_BYTES=1000 ruby ruby/checks_misc.rb > out/checks_misc.txt 2>&1
ruby ruby/checks_merge_edge.rb > out/checks_merge_edge.txt 2>&1
ruby ruby/checks_resolver.rb > out/checks_resolver.txt 2>&1
ruby ruby/interp_checks.rb > out/interp_checks.txt 2>&1
ruby ruby/check_ruby_tags.rb > out/check_ruby_tags.txt 2>&1
echo "done: out/table.md"
