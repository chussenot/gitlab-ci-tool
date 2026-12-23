---
title: Output formats
description: The JSON envelope gitlab-ci-tool/v1, the provenance table of dump --provenance, and the data of includes, explain, trace, where-used, check, diff, lock and simulate.
audience: users
---

# Output formats

Every command accepts `--format json` and then prints one JSON object, the
[envelope](#1-the-envelope), indented by two spaces and ending with a newline. Each
command's result is the `data` member. The same files and arguments always give the same
bytes: key order is fixed and nothing depends on a clock, the environment or map order. `lock` differs: its data depends on
the lockfile found and, with `--allow-network`, on the servers.
The text formats are described with the commands in the [command line](cli.md).

The shapes below are those of the `gitlab-ci-tool/v1` schema. They are documented in the
code, in `internal/render` (`JSONEnvelope`, `ProvenanceJSON`) and `internal/explain`
(`doc.go`); the examples are the output of the binary on the
[three-file project](../tutorials/first-provenance.md#1-create-the-project).

## 1. The envelope

```json
{
  "schema": "gitlab-ci-tool/v1",
  "command": "dump",
  "data": {},
  "diagnostics": []
}
```

| Member | Meaning |
|---|---|
| `schema` | Always `"gitlab-ci-tool/v1"` |
| `command` | The command that produced the output: `check`, `dump`, `includes`, `explain`, `trace`, `where-used`, `diff`, `lock` or `simulate` |
| `data` | The command's result, as described in the sections below; `null` when there is none |
| `diagnostics` | Every diagnostic of the run, in evaluation order: the extended view, which contains the GitLab view. `[]` when there is none, and always for `diff`, which carries each side's in `data` |

Unlike the text format, which prints diagnostics on standard error, JSON carries them in
the envelope, so standard output holds the whole result.

### 1.1 Diagnostic

| Member | Meaning |
|---|---|
| `code` | The [diagnostic code](diagnostics.md), for example `SRC001` |
| `severity` | `error`, `warning` or `info`. In `simulate`, the missing visible job of a pipeline that is `filtered_by_rules` is an `info`: it is an error for `check` only ([why](cli.md#simulate)) |
| `stage` | The stage that recorded it: `loaded`, `included`, `extended`, `referenced`, `merged`, `composed`, `normalized`, `logic` or `simulate` |
| `message` | The tool's wording |
| `gitlab_message` | GitLab's exact text, or `null` when GitLab does not report the condition, or when `simulate` does not know the text of the pipeline's error (`reported` is then `true`) |
| `reported` | `true` when it is part of the GitLab view |
| `certain` | `false` when an unsupported feature or an unreadable source comes before it in GitLab's order, so GitLab might report something else |
| `path` | The dotted path of the offending value, `""` for the whole document |
| `span` | `null`, or `{"doc": "<file>", "start": {"line", "col", "offset"}, "end": {…}}` with the document named by its display text |
| `related` | Other sites: `[{"label", "path", "span"}]` |

Lines and columns are 1-based, columns count code points, offsets are 0-based byte offsets.

## 2. `dump`

Without `--provenance`, `data` is the configuration after `--stage`, with maps as JSON
objects in document order; keys are strings, as in `merged_yaml` (the typed form is in
[provenance](#3-dump---provenance)). A non-ASCII `!!binary` key is written `$bytes:<base64>`
and such a value `{"$bytes": "<base64>"}`, since GitLab does not take either for the text with
the same bytes (`check --format gitlab` prints the text, as the API does). Before the `referenced` stage, a
`!reference` appears as `{"$reference": <payload>}` and a `$[[ ]]` string as its source
text.

```console
$ gitlab-ci-tool dump --format json
{
  "schema": "gitlab-ci-tool/v1",
  "command": "dump",
  "data": {
    ".base-template": {
      "image": "alpine",
      "tags": [
        "docker"
      ],
      "script": [
        "make"
      ]
    },
    ...
```

## 3. `dump --provenance`

With `--format json --provenance`, `data` has two members: `tree` and `$prov`. Output size is
linear in the number of values: each derivation is written once, in a table, and the tree
refers to it by id.

```json
{
  "tree": <node>,
  "$prov": {
    "documents": [ <document>, … ],
    "derivations": { "1": <derivation>, "2": <derivation>, … }
  }
}
```

### 3.1 Node

Every value, map keys included, is an object whose first member is `"$prov"`, the id of its
derivation (a positive integer), followed by one member that holds the value:

| Form | Value |
|---|---|
| `{"$prov": 3, "value": <scalar>}` | A null, boolean, integer, float, string, symbol or binary string |
| `{"$prov": 3, "items": [<node>, …]}` | A sequence |
| `{"$prov": 3, "entries": [{"key": <node>, "value": <node>}, …]}` | A map, in order |
| `{"$prov": 3, "ref": <node>}` | An unresolved `!reference` (its payload) |
| `{"$prov": 3, "template": "<source text>"}` | A string with `$[[ ]]` blocks |

A scalar is encoded as in the oracle's JSON ([fixture format](fixture-format.md)): JSON
`null`, `true`, a number or a string, and the tagged objects `{"$sym": "x"}`,
`{"$float": "inf" | "-inf" | "nan"}`, `{"$bytes": "<base64>"}` and `{"$bigint": "<digits>"}`.
Keys keep their type: `{"$sym": "image"}` and `"image"` differ. A non-ASCII `!!binary` key is
`{"$bytes": "<base64>"}`, or `{"$sym": "$bytes:<base64>"}` once GitLab has made it a Symbol. An alias is
followed: its node is the anchored value, and its `$prov` is the alias's own derivation.

### 3.2 Derivation

```json
{"stage": "extended", "op": "override", "span": <span>, "detail": "by extends, doc0 over [doc2]",
 "inputs": [35], "shadowed": [36]}
```

| Member | Meaning |
|---|---|
| `stage` | A stage name: `loaded`, `included`, `extended`, `referenced`, `merged`, … ([provenance model](../explanation/provenance.md#3-operations)) |
| `op` | An operation: `parse`, `coerce`, `alias`, `yaml-merge`, `duplicate-key`, `include-merge`, `override`, `extends`, `reference`, `inject`, … |
| `span` | Where the operation happened, `{"doc": <id>, "start": {…}, "end": {…}}`, or `null` for a value the tool or GitLab synthesises. `doc` is an id into `documents` |
| `detail` | The one-line summary used by `explain`, or `null`. Documents appear as `doc<N>` |
| `inputs` | Ids of the derivations of the values that contributed |
| `shadowed` | Ids of the derivations of the values this one replaced |

Ids are assigned by one pre-order traversal of the tree (a map entry's key before its
value), and the first time a derivation is met, those it was built from. The table lists them
in ascending order.

### 3.3 Document

```json
{"id": 2, "kind": "local", "display": "templates/base.yml", "sha256": "cd8c21f5…",
 "included_by": {"doc": 1, "span": {…}, "index": 0}}
```

`kind` is `root`, `local`, and later `project`, `remote`, `template`, `component`; it is `inline`
for the `--context` file, listed second, after the root and before the included documents, when
it gives pipeline inputs, and for the lockfile, listed after the first component whose header
has `spec:component`. The root is always document 0.
`included_by` is the include edge that pulled the document in (the including document,
the `include:` item, its index in the list), `null` for the root.

## 4. `includes`

```json
{"root": 0, "documents": [ … ], "edges": [ … ]}
```

| Member | Meaning |
|---|---|
| `documents` | `{"id", "kind", "display", "location"}` per document read, by id; the root is 0, and the `--context` file, of kind `inline`, is 1 when it gives pipeline inputs; the lockfile, also `inline`, is listed when a component's header has `spec:component`. `display` is the name positions use: the path of a local file, the URL of a remote one, `template:NAME`, `project:PROJECT@REF:FILE` (a local include made by such a file: `PROJECT@SHA:FILE`, the SHA cut to 12 digits), and for a component `component:ADDRESS (VERSION, step STEP, PROJECT@SHA:PATH)` from its [lock entry](lockfile.md#entry-types) |
| `edges` | One per `include:` item, in GitLab's processing order |

An edge has `parent` (document id), `child` (document id, `null` when nothing was loaded),
`kind`, `location`, `status`, `index` (position in the parent's include list), `path`
(`include` or `include[1]`), `line`, `col`, `reason`, `inputs` and, after them, `assumptions`,
`requested`, `step`, `version`, `resolved_project`, `resolved_sha` and `resolved_path`. `status` is `loaded`, `failed`
(`reason` is GitLab's message), `unsupported` (`reason` says why the tool did not follow
it; the result is incomplete) or `skipped` (dropped by `include:rules`; `child` is `null`,
`index` is `-1`, and `rule` names the deciding rule, `rules[0]`, or is absent when no rule
matched). `reason` is `null` for a loaded edge. An edge whose location was written with
variables also has `written`, the location as written, and `variables`, one
`{"name", "set", "origin": "context"}` per variable it read. `inputs` lists the entry's
`include:inputs`, `{"name", "line", "col"}` per input with the position of its value, and is
`null` when the entry passes none.

The last seven members come from the edge's [lock entry](lockfile.md#entry-types), the one
the content was read from (a `project`, `remote` or `component` include, and a `local`
include made by such a file), and are `null` when there is none or the entry does not have
the field. `assumptions` lists the server checks the entry assumes to pass offline
(`["download_code"]`), `null` when none. `requested` is the reference as written: a
component's text after `@`, a project file's `ref` (the SHA for a local include made by a
project file). `step` and `version` are a component's resolution step and catalog version
(`null` without a release). `resolved_project`, `resolved_sha` and `resolved_path` are the
project, commit and file the content came from: for a component its template path, for a
project file its `file`. `includes` text shows the assumptions after the line,
`(include[0], line 2, assumes download_code)`.

A file of a header's `spec:include` is an edge too: its
parent is the file that declares the header, its `path` is `spec.include[0]`.

## 5. `explain`

`data` is an Explanation. Fields are always present: an absent position is `null`, an
absent string `""`, an absent list `[]`.

| Member | Meaning |
|---|---|
| `path` | The value's path, dotted: `build.image` |
| `pointer` | The same as a JSON Pointer: `/build/image` |
| `kind` | The tree kind: `str`, `int`, `seq`, `map`, … |
| `value` | The value in Ruby's `inspect` form: `"\"golang:1.25\""` |
| `enclosing` | Steps applied to a collection around the value that carried it along (a `!reference`, an alias, or an entry's in-place `normalize` such as `retry:when`): `{"of": <path>, …<step>}` |
| `origins` | Where the value was written: `[<origin>]` |
| `steps` | The operations on its way, outermost first: `[<step>]` |
| `overrides` | What it replaced: `[<override>]` |

An **origin** is `{"op": "parse" | "inject" | "policy-inject", "pos": <position>, "lexeme", "tag", "style", "reason", "upstream", "includes": [<link>]}`:
`lexeme`, `tag` and `style` say how it was written (`"golang:1.25"`, `"!!str"`, `"plain"`);
`reason` and `upstream` describe a value GitLab synthesises. `includes` is the include chain
from the value's document up to the root.

A **position** is `{"doc": 0, "file": ".gitlab-ci.yml", "line": 4, "col": 10, "offset": 72, "end_line": 4, "end_col": 21, "end_offset": 83}`.

A **chain link** is `{"doc", "file", "kind", "location", "edge", "index", "entry"}`: `edge` is
the index into the `includes` edges (`-1` for the root), `index` the item's index in its
include list (`-1` for the root), `entry` the position of the `include:` item or `null`.

A **step** is `{"depth", "op", "stage", "pos", "detail", "cause", "chain", "target", "tag", "anchor", "docs"}`:
`cause` is set for an `override` (`extends`, `include`, …); `chain` lists
`{"name", "pos"}` for an `extends`; `target` and `tag` describe a `reference`; `anchor` an
alias; `docs` the files of an `include-merge`.

An **override** is `{"op", "cause", "at", "value", "lost": <derived>}`, where `lost` holds
the `origins`, `steps` and `overrides` of the value that was replaced.

## 6. `trace`

`data` is a JobTrace:

| Member | Meaning |
|---|---|
| `job`, `path`, `pos` | The job's name, its path and where its key was written |
| `includes` | The include chain of the job's own document |
| `groups` | The job's keys, grouped by how they arrived |
| `expanded` | Present only for a job `parallel` generated: `{"from", "pos", "instance", "total", "row", "combination"}`, the original job and where it was written, the instance of the total, and for a matrix the row's position and its `NAME=VALUE` variables |

A group is `{"source", "file", "doc", "chain", "base", "target", "tag", "entries": [...]}`.
`source` is `own` (written in the job), `include`, `extends`, `reference` or `injected`;
`chain` lists the `extends` bases with their positions; `base` and `target` name the base
job or the `!reference` target. Each entry is `{"path", "key", "kind", "value",
"enclosing", "origins", "steps", "overrides"}`, the same fields as an Explanation.

## 7. `where-used`

```json
{"uses": [{"path": "build.image", "kind": "str", "value": "\"alpine\"", "role": "shadowed",
           "op": "parse", "pos": <position>}]}
```

`role` is `origin` (the location is where the value was written), `via` (the value reached
its place through an operation recorded there, such as an `extends` at that line) or
`shadowed` (the location holds a value that lost to another). `op` is the operation of the
derivation at that location and `pos` its position.

## 8. `check`

`check --format json` is the one command whose `data` has no tree:

```console
$ gitlab-ci-tool check --format json
{
  "schema": "gitlab-ci-tool/v1",
  "command": "check",
  "data": {
    "verdict": "valid",
    "exit_code": 0,
    "complete": true,
    "gitlab_view": [],
    "not_checked": []
  },
  "diagnostics": []
}
```

| Member | Meaning |
|---|---|
| `verdict` | `valid` (exit 0), `invalid` (exit 1), `incomplete` (exit 2) or `error` (exit 3) |
| `exit_code` | The exit code of the process |
| `complete` | `false` when an unsupported feature or an unreadable source was met |
| `gitlab_view` | What GitLab would report: `[{"severity", "message", "certain"}]` |
| `not_checked` | One string per diagnostic that made the analysis incomplete (a `TOOL`, or a source that could not be read or decoded), in order; `[]` when there is none. A non-empty list goes with `verdict` `incomplete` |

`check --format gitlab` has its own shape, not the envelope: see the
[command line](cli.md#check---format-gitlab).

## 9. `diff`

```json
{"changed": true, "compared": true,
 "a": {"label": "a.yml", "verdict": "valid", "exit_code": 0, "diagnostics": []},
 "b": {"label": "b.yml", "verdict": "valid", "exit_code": 0, "diagnostics": []},
 "global": [<change>],
 "jobs": [{"name": "build", "status": "changed", "a": <site>, "b": <site>, "changes": [<change>]}]}
```

| Member | Meaning |
|---|---|
| `changed` | `true` when the sides differ. The exit code does not say it |
| `compared` | `false` when a side failed (a YAML or include error): `global` and `jobs` are then `[]` and `changed` is `false` |
| `a`, `b` | Each side: its `label` (the entry file, `REV:FILE` with `--rev`), `verdict` and `exit_code` as `check` gives them, and its `diagnostics` as in the [envelope](#11-diagnostic), named by that side's documents |
| `global` | The changes of the top-level keys that are not jobs |
| `jobs` | The jobs that differ, hidden jobs included, in `b`'s order then the removed ones in `a`'s; `status` is `added`, `removed` or `changed`, and `changes` is `[]` unless `changed` |

A **site** is `{"pos": <position>, "includes": [<link>]}`, where the job's key is written,
or `null` on the side without the job. A **change** is `{"path", "status", "a", "b"}`:
`path` is dotted, relative to the job (or the root for `global`), `status` is `added`,
`removed` or `changed`, and `a` and `b` are `null` on the side without the key, else
`{"kind", "value", "enclosing", "origins", "steps", "overrides"}`, the fields of an
[Explanation](#5-explain).

## 10. `lock`

```json
{"exit_code": 2, "lockfile": ".gitlab-ci-tool.lock", "written": true,
 "summary": "1 entries, written",
 "added": ["remote https://example.com/ci.yml"],
 "updated": [], "kept": [], "pruned": [], "dropped": [],
 "unresolved": [{"key": "remote https://example.com/busy.yml", "code": "SRC013",
                 "reason": "could not be resolved, nothing was locked: HTTP 429"}]}
```

| Member | Meaning |
|---|---|
| `exit_code` | The exit code of `lock` |
| `lockfile` | The lockfile's name, at the repository root |
| `written` | Whether the lockfile was written. `false` when nothing but timestamps would change, or when `lock` refuses to write; `summary` says which |
| `summary` | The last line of the text format, without the file name. For people: its wording may change |
| `added`, `updated`, `kept` | The [keys](lockfile.md#entry) of the entries now in the lockfile: new, resolved again to something else, and unchanged (`resolved_at` aside). Together they are the whole lockfile |
| `pruned` | The keys of entries removed because no request uses them |
| `dropped` | The keys of entries removed because no request can match them: they hold a masked value |
| `unresolved` | The requests that no entry answers, with the `SRC` code and the reason. An include `lock` makes no request for (one built from a masked variable) is only in `diagnostics` |

The lists are sorted by key. A usage error, or a lockfile that cannot be read or written, prints
no JSON: the message is on standard error and the exit code is 3.

## 11. `simulate`

```json
{"context": {"label": "push.json", "source": "push", "ref": "main"},
 "pipeline": {"outcome": "created", "message": null, "errors": []},
 "workflow": <decision>,
 "stages": ["build", "test"],
 "jobs": [{"name": "build", "stage": "build", "position": <position>, "created": true,
           "decision": <decision>, "when": {"value": "manual", "position": <position>},
           "allow_failure": {"value": true, "position": null}}]}
```

| Member | Meaning |
|---|---|
| `context` | The context file as given, the pipeline's `source`, and its `ref`: the branch, the tag, or `refs/merge-requests/<iid>/head`. Each of the two is `null` when [`not_known`](cli.md#not_known) says that the file does not have it |
| `pipeline` | `outcome` is `created`, `filtered_by_workflow_rules`, `filtered_by_rules`, `config_error`, `crash` or `undecided` ([what they mean](cli.md#simulate)). `errors` are GitLab's errors in its order, as far as they are certain, and `message` the text the pipeline holds: the errors joined by a newline, with `&`, `<` and `>` written as HTML entities, as GitLab stores them. For a `crash`, `errors` holds the Ruby error alone, which GitLab shows nobody. `message` is `null` for `created`, `crash` and `undecided`, when the tool does not reproduce the text, when a name in an error is [not certain](cli.md#simulate), and when a job is undecided or something is not checked: GitLab's text may then hold more than `errors` |
| `workflow` | The decision of `workflow:rules`, `null` when the configuration is invalid or not fully checked |
| `stages` | The stages that hold a created job, in order |
| `jobs` | Every job after `parallel`, by stage, then in the order of the configuration; `null` when the configuration is invalid or not fully checked |

A job's `created` is `true`, `false`, or `null` when undecided or when GitLab can crash while it creates the job. With the outcomes
`config_error`, `crash` and `filtered_by_rules` it says what the rules decide, though GitLab creates no
pipeline. `decision` is `null` when the job was not evaluated: `workflow:rules` leaves the
pipeline out, or is undecided. A created job also has `when` and `allow_failure`, and, when
set, `start_in`, each `{"value", "position"}` with a `null` position for a value GitLab gives;
`needs` when GitLab orders the job by its needs or the job needs one of this pipeline (empty with
`needs: []`, or when no other need is left; absent, the job waits for the stages before it), and
`dropped_needs`, the optional needs of jobs that are
not created (GitLab gives no error for them and still keeps their records; `needs` leaves
them out), each `{"job", "artifacts", "optional", "created", "position"}`; and `failure_reason`
(`rules_parse_failure`) when GitLab creates it already failed.

A `needs` that lists a job does not say which of the two it is. A trigger job that mirrors
another project's pipeline and also needs a job (`needs: [a, {pipeline: other/project}]`) lists
`a`, and GitLab still orders it by its stage. `simulate` does not print the ordering;
`dump --stage normalized` shows the job's `scheduling_type`.

Only part of this is compared with GitLab. A recorded pipeline holds its outcome, its error,
and for each created job the name, `stage`, `when`, `allow_failure`, `failure_reason`, `start_in`
and the needs GitLab keeps, which are `needs` and `dropped_needs` together; the
[compatibility cases](fixture-format.md#comparison) compare those. Every position and every
decision record come from reading GitLab's code and are checked by the
tool's own tests only, as is what a matching rule does to a job's variables.

A **decision** is:

| Member | Meaning |
|---|---|
| `outcome` | `included` or `excluded` for `workflow`; `when:<value>` or `excluded` for a job; `undecided`; or `failed`, when a rule cannot be parsed |
| `matched`, `position` | The index and the position of the rule that matched, `null` when none did |
| `default` | `true` when nothing was written to decide, or only GitLab's default `only` did |
| `clauses` | Every clause evaluated, in order, those of the rules that did not match included |

A **clause** is `{"rule", "kind", "expression", "result", "reason", "variables",
"comparisons", "files", "position"}`. `kind` is `if`, `changes`, `exists`, `only` or
`except`; `result` is `"true"`, `"false"` or `"undecided"`, a string. `reason` says what the
other members do not (no diff, the missing fact, GitLab's error), or is `null`. `files` are the
files a `changes` or `exists` matched.

- `variables`: `{"name", "state", "value", "source", "position", "shadowed"}` per variable or
  context field read, in order. `state` is `defined`, `undefined` (GitLab reads null) or
  `unknown`; `source` is the context field or entry, `job variables` or `global variables`;
  `shadowed` lists `{"source", "position"}` for the definitions it hid, the strongest first.
- `comparisons`: `{"left", "op", "right", "offset", "as_text", "result"}` per comparison
  evaluated; what `&&` or `||` skipped is not there. An operand is `{"kind", "value",
  "variable"}`: `kind` is `nil`, `string`, `bool`, `regexp` or `number`, and `variable` the
  variable it was read from, or `null`. `offset` is the operator's byte offset in the
  expression. `as_text` is `true` when the right side of `=~` is not a pattern, and GitLab
  looks for the left side in it.

A masked variable's value is `[MASKED]`, in an operand too.

`explain --why-not JOB --format json` has the envelope's `command` `explain` and the `data`
`{"job", "created", "decision", "pipeline", "workflow"}`, the same objects for one job.
