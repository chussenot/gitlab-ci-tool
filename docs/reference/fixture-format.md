---
title: "Compatibility fixture format"
description: "The txtar layout of a compatibility case, the oracle's JSON result, and how results are compared."
audience: contributors
---

# Compatibility fixture format

A compatibility case is one [txtar](https://pkg.go.dev/golang.org/x/tools/txtar) archive
under `testdata/compat/<area>/<name>.txtar`. The reasons are in
[Testing strategy](../explanation/testing.md#2-compatibility-fixtures).

## Archive layout

The comment (text before the first file) is a one-line description, then header lines:

| Header | Required | Value |
|---|---|---|
| `area:` | yes | `yaml`, `include`, `extends`, `reference`, `stages`, … |
| `features:` | yes | Flow list of feature ids from the [matrix](gitlab-compatibility.md), e.g. `[extends.multi-level]` |
| `source:` | yes | `hand-written`, `spec-mined:<upstream path>:<line>`, `corpus:<path>` or `template:<path>` |

Files:

| File | Written by | Content |
|---|---|---|
| `case.yaml` | author | `entry` (default `.gitlab-ci.yml`), `mode` (`lint` or `pipeline`, default `pipeline`), `settings`, `feature_flags`, `variables` (maps, default empty) |
| any other path not under `expected/` | author | The repository files of the case |
| `expected/gitlab-src@v<version>-<edition>.json` | **recorder only** | The oracle result below |

Every file's content is kept exactly as written: unlike `golang.org/x/tools/txtar`,
neither the reader (`internal/compat/txtar.go`, the contract) nor the recorder adds a
final newline. A file that does not end in a newline can therefore only be the last
member of the archive (the marker after any other member starts a new line). The
recorder keeps it last and writes `expected/` just before it; an archive with two
such files cannot be written.

## Oracle result

One JSON object. Object key order is significant wherever GitLab's is.

| Field | Type | Meaning |
|---|---|---|
| `stamp` | object | `oracle` (`gitlab-src`), `gitlab_version`, `gitlab_commit`, `edition`, `ruby`, `psych`, `libyaml`, `feature_flags`, `settings`, `recorded_at` |
| `valid` | bool | `YamlProcessor::Result#valid?` |
| `errors` | string[] | GitLab's messages, in order |
| `warnings` | string[] | In order |
| `yaml_error` | object or null | For a YAML syntax error: `line`, `column`, `problem`, `context` as Psych reports them |
| `merged` | value or null | `Config#to_hash` with keys stringified, as an ordered JSON value; null when loading failed |
| `merged_yaml` | string or null | GitLab's own `merged_yaml` text |
| `stages` | string[] or null | |
| `jobs` | object[] or null | `Result#builds`, in order |
| `includes` | object[] or null | GitLab's include metadata: `type`, `location`, `blob`, `raw`, `extra`, `context_project`, `context_sha` |

Values JSON cannot carry are tagged objects with a single key: `{"$sym": "name"}` for a
Ruby Symbol, `{"$float": "inf" | "-inf" | "nan"}`, `{"$bytes": "<base64>"}` for a binary
string, `{"$bigint": "<digits>"}` for an integer beyond 64 bits.

Strings are recorded as GitLab produced them, with one normalisation: the address in a
Ruby object's default `inspect` (`#<Gitlab::Ci::Config::Yaml::Tags::Reference:0x00007f…>`,
also downcased inside error messages) is replaced by `0xXXXXXXXX`, in `errors`,
`warnings`, `merged` keys and values, `merged_yaml` and `jobs`. GitLab prints one when a
`!reference` is used as a mapping key; the real address changes on every run.

`recorded_at` is the only field that changes between two recordings of the same case; the
recorder keeps the previous value when nothing else changed.

## Comparison

| Field | Policy |
|---|---|
| `valid`, `stages`, `includes` | exact |
| `errors`, `warnings` | exact, ordered; only the tool's GitLab view is compared |
| YAML syntax errors | `category`: both sides report a syntax error, with the same `line` |
| `merged`, `jobs` | exact, key order included |
| Ruby object addresses | in every compared string, `#<Name:0x<hex>>` (case-insensitive name) is compared as `#<Name:0xXXXXXXXX>`: the tool normalises its own output the same way before comparing |

A field is compared only once the tool implements the stage that produces it; until then
the case counts as not implemented, not as failed.

## Known differences

`testdata/compat/known-differences.yaml` is a list of `case` (path), `id`, `reason` and
`feature`. A mismatching case not listed fails the build. A listed case that passes fails
too, so the list cannot rot.
