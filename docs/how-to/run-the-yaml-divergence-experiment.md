---
title: "Run the YAML divergence experiment"
description: "Reproduce the comparison of Psych, as GitLab calls it, with the Go YAML libraries."
audience: contributors
---

# Run the YAML divergence experiment

A differential experiment comparing **Psych as GitLab calls it** with the Go YAML libraries
that a reimplementation could use. It supports
[YAML and interpolation](../explanation/research/yaml-and-interpolation.md) §E and
[ADR-0004](../explanation/decisions/0004-yaml-parsing-layer.md).

This is research tooling, not product code. It will be replaced by the YAML compatibility
fixtures under `testdata/compat/yaml/` once the `yamlx` package exists.

## Contents

The experiment lives in [`tools/yaml-divergence/`](../../tools/yaml-divergence/); paths below are relative to it.

| Path | Role |
|---|---|
| `gen/gen_corpus.rb` | Writes the 90-file tricky corpus to `corpus/` (generated, not committed) |
| `corpus-pos/` | Hand-written cases for positions, multi-document splitting and encoding |
| `ruby/gitlab_shim.rb` | Loads GitLab's **real** loader, `MultiDocYaml`, `!reference` tags, `Yaml::Result` and interpolation code from a checkout, with minimal stubs |
| `ruby/run_psych.rb` | Per corpus file: raw `YAML.safe_load` with GitLab's options, key-sorted output, and the GitLab loader result |
| `ruby/checks_*.rb`, `ruby/interp_checks.rb`, `ruby/check_ruby_tags.rb` | Targeted probes (merge keys, `!reference` resolver, interpolation, `!ruby/*` tags, size limits) |
| `ruby/memsize.rb` | Measures `ObjectSpace.memsize_of` for the "parsed YAML is too big" check |
| `ruby/make_table.rb` | Builds the divergence table |
| `go/cmd/yamlexp` | Decodes with `gopkg.in/yaml.v3`, `go.yaml.in/yaml/v4`, `goccy/go-yaml` and dumps node trees with positions |
| `results/` | Output of the recorded run (Ruby 3.3.6, Psych 5.1.2, libyaml 0.2.5, Go 1.24.7) |

## Run

Requirements: Ruby 3.3+ with `activesupport` 8.0 and `re2`, Go 1.24+, and a checkout of
`gitlab-org/gitlab` at the pinned commit.

```bash
cd tools/yaml-divergence
export GITLAB_SRC=/path/to/gitlab-org/gitlab
bash run_all.sh                                    # -> out/table.md, out/psych.jsonl, out/go.tsv, out/nodes/*
PSYCH522_GEM_DIR=/path/to/gems522 bash run_all.sh  # also compare Psych 5.2.2
```

To install Psych 5.2.2 side by side:
`gem install psych -v 5.2.2 --ignore-dependencies --install-dir /path/to/gems522`.

## Headline results

- 47 of 90 inputs diverge from Psych for at least one Go library.
- `goccy/go-yaml` corrupts data (drops tabs in plain scalars, keeps a BOM in keys, reverses
  `<<: [*a, *b]` precedence, turns cyclic aliases into `null`, expands alias bombs without limit).
- `yaml.v3` and `yaml/v4` resolve YAML 1.2 Core, not Psych's YAML 1.1 dialect, reject duplicate
  keys and repeated `<<`, and implement the spec's merge-key precedence rather than Psych's.
- The libyaml port inside `yaml.v3` matched libyaml's accept/reject decisions on every corpus
  file except `%YAML 1.2`, which GitLab rejects earlier anyway.

## Known limits

- Local Ruby is 3.3.6; GitLab production pins Ruby 3.4.13 (see the note's open items).
- Error message *texts* of the yaml.v3 scanner were not fuzzed against libyaml.
