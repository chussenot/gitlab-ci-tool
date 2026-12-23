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
| `features:` | yes | Flow list of feature ids from the [matrix](gitlab-compatibility.md), e.g. `[extends.multi-level]`. It must list every feature the tool reports as not checked on the case (a `TOOL` diagnostic, one id each, e.g. `keyword.release`, `expr`): the replay fails a case that does not, so a slice-2 keyword's matrix row never counts a case blocked by a later slice |
| `source:` | yes | `hand-written`, `spec-mined:<upstream path>:<line>`, `corpus:<path>` or `template:<path>`. `corpus:tools/oracle/lib/mining_seeds.rb` marks a case of the miner's seed table: edit the table, `mine` rewrites the case |

Files:

| File | Written by | Content |
|---|---|---|
| `case.yaml` | author | `entry` (default `.gitlab-ci.yml`; the archive must hold that file), `mode` (`lint`, `pipeline` or `dry_run`, default `pipeline`), `settings`, `feature_flags`, `variables` (maps, default empty). `settings` may not hold `ruby`: each Ruby has its own recording. In mode `dry_run`, `variables` is refused |
| `context.json` | author | Mode `dry_run` only, and required there: the pipeline the case asks about, as a [`--context` file](cli.md#context-file) with a `pipeline`. The tool and the oracle read the same bytes; [what the oracle honours and refuses](../how-to/record-compatibility-fixtures.md#add-a-dry_run-case). Not a repository file |
| `external.yaml` | author | Optional. What lies outside the repository, for the oracle: remote responses, other projects, the changed paths ([format](../how-to/record-compatibility-fixtures.md#2-write-a-case)). In mode `dry_run`, `changes` and `compare_to` are refused: `changed_paths` and `diffs` of `context.json` say it. Not a repository file |
| `.gitlab-ci-tool.lock`, `.gitlab-ci-tool/store/sha256/<hex>` | generator | The lockfile and store objects of the requests the case makes to what `external.yaml` declares, as `lock` would write them (fixed `generated_at`/`resolved_at`, tool `gitlab-ci-tool compat-fixtures`). Only with an `external.yaml`, and absent when the case makes no external request. Not repository files: the replay reads them through `lock.Reader`, the oracle ignores them. Regenerate with `go test ./internal/compat -run TestCaseLocks -update-locks`; the same test, in `mise run check`, fails when they differ from what `external.yaml` generates ([how-to](../how-to/record-compatibility-fixtures.md#the-lockfile-of-an-external-case)) |
| any other path not under `expected/` | author | The repository files of the case |
| `expected/gitlab-src@v<version>-<edition>.json` | **recorder only** | The oracle result below, under the default Ruby of the pin (the first of `gitlab-pin.yaml` `ruby`, 3.3.14) |
| `expected/gitlab-src@v<version>-<edition>+ruby-<ruby>.json` | **recorder only** | The result under another pinned Ruby (3.4.13), present only when it differs from the default one apart from `stamp`; without it, that Ruby's expected answer is the default one. Never without the default recording |

Every file's content is kept exactly as written: unlike `golang.org/x/tools/txtar`,
neither the reader (`internal/compat/txtar.go`, the contract) nor the recorder adds a
final newline. A file that does not end in a newline can therefore only be the last
member of the archive (the marker after any other member starts a new line). The
recorder keeps it last and writes `expected/` just before it; an archive with two
such files cannot be written. Two members with the same name are an error, for the
reader and the recorder alike.

## Oracle result

One JSON object. Object key order is significant wherever GitLab's is.

| Field | Type | Meaning |
|---|---|---|
| `stamp` | object | `oracle` (`gitlab-src`), `gitlab_version`, `gitlab_commit`, `edition`, `ruby` (the Ruby that answered, one of the pin; the runner refuses any other, or a Ruby that does not match the file name), `psych`, `libyaml`, `feature_flags`, `settings`, `recorded_at` |
| `valid` | bool | `YamlProcessor::Result#valid?` |
| `errors` | string[] | GitLab's messages, in order |
| `warnings` | string[] | In order |
| `yaml_error` | object or null | For a YAML syntax error: `line`, `column` (both required), `problem`, `context` as Psych reports them |
| `merged` | value or null | `Config#to_hash` with keys stringified, as an ordered JSON value; null when loading failed |
| `merged_yaml` | string or null | GitLab's own `merged_yaml` text |
| `stages` | string[] or null | `Result#stages`; a symbol is `{"$sym": …}`, a non-ASCII `!!binary` one `{"$bytes": …}` |
| `jobs` | object[] or null | `Result#builds`, in order |
| `composed` | object or null | `{stages, jobs}`: `Config#stages` and `Config#jobs`, the entry stage's output (O2), whenever `Config` was built and is valid, even if logical validation then fails the result (`jobs` is null then); null otherwise. `jobs` here is a mapping of job name to the entry's value, not `Result#builds`. After `jobs` |
| `includes` | object[] or null | GitLab's include metadata: `type`, `location`, `blob`, `raw`, `extra`, `context_project`, `context_sha` |
| `pipeline` | object | Mode `dry_run` only, and always there: which jobs GitLab creates (observation point O4), below |

A `dry_run` recording holds the fields above for the same configuration, and `pipeline`:

```json
"pipeline": {
  "outcome": "created",
  "errors": [],
  "jobs": [
    {"name": "deploy", "stage": "test", "when": "manual", "allow_failure": true, "failure_reason": null,
     "needs": [{"name": "build", "artifacts": true, "optional": false}], "start_in": null}
  ]
}
```

`outcome` is `created`, `filtered_by_workflow_rules`, `filtered_by_rules`, `config_error` or
`crash`; `errors` holds the pipeline's messages, in order, or for a `crash`, where GitLab raises while it seeds the
jobs and creates no pipeline, the Ruby error (`<class>: <message>`); `jobs` the created jobs, in order, and none
unless the outcome is `created`. `failure_reason` is null, or why GitLab creates the job already
failed (`rules_parse_failure`). `needs` and `start_in` are always there:

- `needs` is the list of need records GitLab builds for the job, in its order: the needs of the
  matching rule when it has some, else the job's, after `parallel` expansion. GitLab keeps a record
  of an optional need of a job that is not created, and of a need it does not check (one of a rule,
  or of a job created already failed), so a name can be of no job of the pipeline.
- `needs` is `null` when there is no record and GitLab orders the job by its stage, and `[]` when
  there is none and GitLab orders the job by its needs (its `scheduling_type` is `dag`), so that it
  waits for no job. `needs: []` gives `[]`, and so does a list with only needs of another pipeline
  (`pipeline` and `job`). A job without the keyword, or with `needs: {pipeline: …}` alone, gives
  `null`.
- A list that holds a record does not say that GitLab orders the job by its needs. A trigger job
  that mirrors another project's pipeline and also needs a job
  (`needs: [a, {pipeline: other/project}]`) keeps the record of `a`, and GitLab orders it by its
  stage (`lib/gitlab/ci/config/entry/bridge.rb:74`). A recorded pipeline does not hold the
  `scheduling_type`; the recorded builds of the same case do (`simulate/needs-empty-or-none`, job
  `mirror-and-need`).
- `start_in` is the delay as GitLab keeps it in the job's options, the text of the configuration
  (`1 day`), or `null` when the job has none.

Numbers keep Ruby's types: a number written with a fraction or an exponent (`1.0`,
`1.0e+20`; Ruby always writes one for a Float) is a Float, any other an Integer. An
Integer never equals a Float, so `1` and `1.0` differ; two Floats compare by value.

Values JSON cannot carry are tagged objects with a single key: `{"$sym": "name"}` for a
Ruby Symbol, `{"$float": "inf" | "-inf" | "nan"}`, `{"$bytes": "<base64>"}` for a non-ASCII
binary string (`!!binary`), `{"$bigint": "<digits>"}` for an integer beyond 64 bits. In Ruby a
non-ASCII binary string is not equal to the UTF-8 one with the same bytes, so its text would
be another value; an ASCII-only one equals its text and is written as a string. A key that is
a non-ASCII binary string is written `$bytes:<base64>` (a hash can hold it beside the UTF-8
one), and the Symbol of one `{"$sym": "$bytes:<base64>"}`.

The rule applies to every field that holds configuration values: `merged`, `stages`, `jobs`,
`composed` and `includes`. The fields that hold text GitLab wrote for a reader (`errors`,
`warnings`, `yaml_error`, `merged_yaml`) are always JSON strings, even when a binary string is
part of the message.

A `!reference` left unresolved in include metadata (`extra`) is written as the CI Lint API
prints GitLab's object, not as a tag: `{"data": {"tag": "!reference", "style": 1, "seq":
[".a", "b"], "scalar": null, "map": {}}}`.

Strings are recorded as GitLab produced them, with one normalisation: the address in a
Ruby object's default `inspect` (`#<Gitlab::Ci::Config::Yaml::Tags::Reference:0x00007f…>`,
also downcased inside error messages, or with the `<` as `\u003c` where one shows JSON) is replaced by `0xXXXXXXXX`, in `errors`,
`warnings`, `merged` keys and values, `merged_yaml` and `jobs`. GitLab prints one when a
`!reference` is used as a mapping key; the real address changes on every run.

`recorded_at` is the only field that changes between two recordings of the same case; the
recorder keeps the previous value when nothing else changed.

## Comparison

| Field | Policy |
|---|---|
| `valid`, `stages`, `includes` | exact |
| `errors`, `warnings` | exact, ordered; only the tool's GitLab view is compared |
| YAML syntax errors | exact: when `yaml_error` is recorded, the tool reports exactly one error, flagged as a YAML syntax error, at the same `line` and `column` and with the recorded text. This policy reads both `errors` and `yaml_error`, so it applies only when the tool implements both, and then covers both |
| `merged`, `jobs`, `composed` | exact, key order included |
| `pipeline` | exact: the outcome; the messages, in order; the created jobs, in order, each with its stage, `when`, `allow_failure`, `failure_reason`, `start_in` and `needs`. The tool's `needs` and `dropped_needs` are together the recorded list: `dropped_needs` must be exactly the optional needs of jobs that are not in the recorded pipeline, `needs` the others, both in GitLab's order, and each need's `created` must say whether the recorded pipeline has its job. `null` and `[]` differ. Nothing else GitLab decides at creation is recorded or compared: not why, nor variable values, tags, `workflow:name` or `auto_cancel` |
| Ruby object addresses | in every compared string, `#<Name:0x<hex>>` (case-insensitive name) is compared as `#<Name:0xXXXXXXXX>`: the tool normalises its own output the same way before comparing |

`stamp` and `merged_yaml` are not compared.

A field is compared only once the tool implements the stage that produces it. A case's
status follows from the fields its recording holds (`valid`, `errors`, `warnings`,
`yaml_error`, `merged`, `stages`, `jobs`, `composed`, `includes`, `pipeline`; a field absent from the recording is
not one of them):

| Compared fields | Recorded fields not compared | Status |
|---|---|---|
| one differs | any | `fail` (or `known-difference`, if listed) |
| all match | none | `pass` |
| all match | any | `not-implemented`; the results file names the fields not compared (`not_compared`) |
| none | | `not-implemented` |

`stages` and `jobs` (GitLab's `Result#builds`, observation point O3) are compared like every
other field since slice 3: no case passes without them. The slice-2 status `pass-at-o2`,
for a case whose only uncompared fields were those two, is gone.

Every `not-implemented` case also names, in `blocked_by`, why the engine did not claim
every field: the feature id of each `TOOL` diagnostic it met (`expr`, `include.template`, …)
or a reason of the engine adapter (`case.feature-flags` for a feature flag the pinned profile
does not list or a value that is not a boolean, `render.merged` for a value it cannot write, the code of an
incomplete diagnostic such as an unreadable source). The replay test logs the count of cases
per status and of not-implemented cases per reason.

The `pipeline` of a `dry_run` case is compared with what `simulate` answers for its
`context.json`. When that answer is undecided the case is `not-implemented`, never `pass`,
and `blocked_by` names each fact the context does not give (`case.context.CI_COMMIT_MESSAGE`).

A recorded `null` is a recorded value, not an absence: GitLab writes `merged`, `stages`,
`jobs` and `includes` as null when processing stops on an error, and a case is not passed
until the tool reproduces that null too. A tool claims a field for a case only when it
computes it; a tool that knows processing stops at the first error can claim `stages` and
`jobs` (null) for the results it finds invalid while it cannot yet compose them for valid
ones. This is the stricter reading of the spec, which says only that a case with an
uncompared field is not implemented.

The matrix generator keeps the statuses above, and shows, for a feature whose cases are
not implemented, how many of them match on every field compared so far and which fields
they still wait for.

## Known differences

`testdata/compat/known-differences.yaml` is a list of `case` (path), `id`, `reason` and
`feature`. A mismatching case not listed fails the build. A listed case that passes fails
too, so the list cannot rot, and so does one that has no recording or is not implemented:
an entry tolerates a difference the runner has seen, never one it cannot judge yet.
