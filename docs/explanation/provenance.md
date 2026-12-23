---
title: "Provenance model"
description: "How every value carries its derivation back to source positions, through includes, anchors, extends, !reference and defaults."
audience: contributors
---

# Provenance model

> Status: **partly built**. Stages 1-5 record provenance as described here (operations
> `parse` through `reference`, and `inject` for edge stages and include metadata); the operations of stages 6-8
> are specified, not built. The model is binding: deviations require an ADR.

Provenance is the reason this project exists. GitLab answers "what is the final
configuration?"; `gitlab-ci-tool` must also answer "how did it get that way?" for every
individual value.

## 1. Why provenance cannot be bolted on

GitLab loses all source information at the very first step. `Gitlab::Config::Loader::Yaml`
hands the document to Psych and gets back plain Ruby hashes with symbol keys
(see [research/processing-pipeline.md](research/processing-pipeline.md)). Every later stage
— include merging, `extends`, `!reference`, `default:` inheritance, `parallel:matrix`
expansion — is a hash-to-hash transformation over those anonymous values. GitLab error
messages therefore carry *key paths* (`jobs:build:script config should be ...`), never
line numbers.

Three consequences shape our design:

1. **Positions must be captured at parse time** and carried by every value, because no later
   stage can recover them.
2. **Every transformation must be re-implemented to carry provenance through it.** A
   GitLab-style `deep_merge` over plain maps would discard which side won. Our merge, extends,
   reference and inheritance operations are provenance-aware by construction.
3. **Provenance is a property of the data model, not a separate stage.** The proposal in the
   project brief listed a "provenance engine" next to the parser, resolver, composer and
   validator. We keep that name for the *query layer* (`trace`, `explain`), but the recording
   happens inside each stage, on the values themselves. A separate engine that tried to
   reconstruct history after the fact would have nothing to reconstruct from.

## 2. Core concepts

```
Document ──(IncludeEdge)──▶ Document ──▶ ...           the include graph
   │
   └── Pos {doc, line, col, offset}                      where a token was written
          ▲
          │ leaf derivations point at positions
          │
Node ──▶ Derivation {op, stage, pos?, inputs[], shadowed[], detail}
                         ▲        │
                         └────────┘  derivations form a DAG back to source positions
```

### 2.1 Document

A `Document` is one fetched configuration source.

| Field | Meaning |
|---|---|
| `ID` | Dense integer, stable within one run, assigned in include-resolution order. |
| `Kind` | `root`, `local`, `project`, `remote`, `template`, `component`, `artifact`, `inline` (stdin/API content, the `--context` file when it gives pipeline inputs, and the lockfile when a component reads its `component` context), `injected` (recorded server-side injection, see §6). |
| `Location` | The location **as GitLab names it** in `includes` metadata (e.g. `templates/base.yml`, `https://…`, `Auto-DevOps.gitlab-ci.yml`). Used for parity output. |
| `Display` | Human-friendly path relative to the working directory. |
| `Project`, `Ref`, `SHA` | Context project/ref/sha the document was resolved against (drives nested relative includes). |
| `Digest` | `sha256` of the exact bytes parsed. Ties provenance to content, enables lockfiles and caches. |
| `IncludedBy` | The `IncludeEdge` that pulled this document in; `nil` for the root. |

### 2.2 IncludeEdge

An `IncludeEdge` records *why* a document is part of the configuration.

| Field | Meaning |
|---|---|
| `Parent` | Including document. |
| `Entry` | Position of the `include:` item in the parent (the exact list element or scalar). |
| `Index` | Position of the item in the parent's `include:` list (merge order). |
| `Expanded` | For wildcards and variable-expanded locations: the original pattern and the expansion. |
| `Rules` | The evaluated `include:rules` outcome (which rule matched, against which context). |
| `Inputs` | The `include:inputs` node passed to the document (with its own provenance). |

The include chain of any value is obtained by walking `IncludedBy` from its document to the
root. Include *filtering* (a rule that excluded an include) is recorded as an edge with
`Rules.Outcome = excluded` and no child document, so `includes` and `explain` can show
"this include was skipped, because…".

### 2.3 Pos

`Pos{Doc, Line, Col, Offset}` — 1-based line and column, column counted in Unicode code
points (libyaml's convention, which both Psych and the Go parser we use inherit), plus a
0-based byte offset. Spans (`Start`, `End`) are kept for scalars so diagnostics can
underline exact text. Keys and values have separate positions: the position of `image:` and
the position of `golang:1.25` are both recorded.

### 2.4 Node

`Node` is the single value type for configuration data at every stage: map, sequence, string,
integer, float, boolean, null, plus the two GitLab-specific transient kinds
`Reference` (an unresolved `!reference [...]`) and, inside the interpolation stage only,
`Template` (a string containing `$[[ ... ]]`).

Nodes are **immutable and structurally shared**. A stage that changes nothing in a subtree
returns the same pointers, so unchanged subtrees keep their provenance for free and memory
stays proportional to what actually changed.

Maps preserve insertion order. GitLab's Ruby hashes are insertion-ordered and that order is
observable (job order in merged YAML, merge precedence), so a Go `map` is never used to hold
configuration data.

### 2.5 Derivation

Each `Node` points to exactly one `Derivation` describing how that node came to exist:

```go
type Derivation struct {
    Op       Op            // what happened (see §3)
    Stage    Stage         // which pipeline stage did it
    Pos      *Span         // where it happened, when there is a syntactic site
    Inputs   []*Derivation // values that contributed to this node
    Shadowed []*Derivation // values that this node replaced (overrides)
    Detail   Detail        // op-specific facts (extends chain, reference path, matrix row, lexeme…)
}
```

Derivations form a DAG whose leaves are `OpParse` derivations pointing at source positions.
This is "why-provenance" in database terms: the set of leaves reachable through `Inputs` is
exactly the set of original values that contributed to the final value; the `Shadowed` edges
are the definitions that lost. The one exception is the second input of `reference` (below):
the `!reference` tag's own derivation is kept so its route stays visible, but the tag did not
write the value, so `Derivation.Origins` does not follow it.

## 3. Operations

| Op | Stage (`prov.Stage` name) | Produced when | Inputs | Shadowed | Detail |
|---|---|---|---|---|---|
| `parse` | loaded | A value is read from a document | – | – | lexeme, style (plain/quoted/block), resolved YAML tag |
| `coerce` | loaded | A plain scalar is resolved by YAML 1.1 rules to a non-string (`on` → `true`, `1.10` → `1.1`, `010` → `8`) | parse (a key converted twice, `!!binary` then to a Symbol, is one step) | – | original lexeme, rule applied |
| `alias` | loaded | `*anchor` is expanded | anchor value | – | anchor name, alias position |
| `yaml-merge` | loaded | A `<<:` merge key contributes keys | merged map(s) | keys overridden by the explicit map | merge order |
| `duplicate-key` | loaded | A mapping repeats a key (Psych keeps the last) | last value | earlier values | – |
| `interpolate` | loaded | `$[[ inputs.x ]]` is replaced | template string, each input value used | – | input names, functions applied |
| `input-default` | loaded | An input takes its `spec:inputs:<name>:default` | the default node | – | input name |
| `include-merge` | included | Documents are deep-merged into the root | the merged maps | – | document order |
| `override` | included, loaded, extended, injected, composed, normalized | A deep-merge replaces a non-map value | the winning value | the losing value(s) | which operation caused it |
| `extends` | extended | A job inherits a key from an `extends` base | base value | – | base job, full chain |
| `reference` | referenced | `!reference [a, b]` is replaced | target value, then the tag's own derivation (the `extends` or `<<` route that brought the tag to the job; not an origin) | – | reference path, tag position |
| `flatten` | entry (`composed`) | A keyword's nested sequences are flattened when its value is built (`script`, `rules`, `stages`) | the nested sequences | – | nesting depth |
| `inject` | merged, included, composed, normalized | The engine synthesises a value GitLab also synthesises (`.pre`/`.post` stages, default stage list, `when: on_success`, the `project` and `ref` metadata of a project include) | – | – | GitLab source reference |
| `default` | composed | A job inherits a key from `default:` | the `default:` value | – | key, `inherit:default` decision |
| `inherit-variables` | composed | A job receives a global variable | the global variable | the job-level value, if any | `inherit:variables` decision |
| `normalize` | composed, normalized | A shorthand is expanded to its canonical form (`image: x` → `{name: x}`, `needs: [a]` → `{job: [{name: a, artifacts: true, optional: false}]}`) | the shorthand | – | GitLab entry class |
| `matrix-expand` | normalized | A `parallel` job is cloned per instance | original job, matrix row | – | instance, total, generated name |
| `policy-inject` | injected | A value present in a recorded GitLab result has no source in the repository (EE pipeline execution / scan execution policies, required templates) | – | – | `<kind>: <source>` of the recorded injection |

A pipeline input given by the `--context` file is a fact the user wrote, not a value GitLab
synthesises: it is a `parse`, positioned in that file, and so is each value inside an array or
an object. The root document keeps ID 0; the context file is 1, before the included documents. The
lexeme of a JSON string written with escapes is not recorded (it is empty, with style `none`):
a masked value spelled with escapes would not be recognised, and masked, in an output.

A value of a component's context (`$[[ component.name ]]`, `sha`, `version`, `reference`) is read
from the component's [lock entry](../reference/lockfile.md#entry-types): it is a `parse` too,
positioned in the lockfile, which is then a document of the run, registered when the first
component whose header has `spec:component` is loaded. The empty `version` of an entry is GitLab's nil. An
entry that is in no file yet (one `lock` has just resolved, while it runs), or whose values the
file writes under names in another case, is positioned in the entry as `lock` writes it: a
document of its own, named `lock entry "<key>" as lock writes it`, so that no position claims a
line of the file on disk.

`flatten` is not part of reference resolution. `!reference` leaves a nested sequence in
place (`merged_yaml` shows it); GitLab flattens it later, per keyword, when the entry class
builds its value (`Array(cfg).flatten` in `Commands`, `Rules`, `Stages`). It therefore
belongs to the entry stage, `composed` (`opStages` in `internal/prov/op.go` agrees). No code
emits it yet.

`override` is the operation that answers "which definition overrides this value?". It is
emitted by every merge-like operation, so the same query works whether the override came from
an include, an `extends` chain, a YAML merge key or `default:`.

When the two sides of a merge are the same written value (one value reaching a key by two
routes, such as `<<: *t` and `extends: .t`), nothing is replaced and no `override` is recorded.
The result gets a *join*: a derivation of the merging op (`extends`, `yaml-merge`,
`include-merge`) with no position and no detail, whose inputs are the winning side's
derivation, then the other side's. A join is not a step of its own: `explain` and `trace` show
each input's route, and `where-used` finds the value from either route's line
([ADR-0010](decisions/0010-origins-and-routes.md), rule 2).

## 4. Answering the questions from the brief

| Question | Query |
|---|---|
| Which file originally defined it? On which line and column? | Leaves of the derivation DAG → `Pos` → `Document`. |
| Was it imported through an include? Which include chain led to it? | Leaf `Document.IncludedBy` chain. |
| Was it inherited through `extends`? | An `extends` derivation on the path from the node to its leaves; `Detail` names the chain. |
| Was it overridden by another definition? | `Shadowed` of the node's `override` derivation (and recursively of its inputs). |
| Was it generated or transformed by the parser? | `alias`, `yaml-merge`, `coerce`, `interpolate` derivations. |
| Which original values contributed to the final result? | All leaves reachable through `Inputs` (`Derivation.Origins`, which skips a `!reference` tag's route). |
| Why does this job use this image? | `trace --job J --key image`: render the derivation DAG of `jobs.J.image`. |
| Where does this variable come from? | `trace --job J --variable V`: global vs job vs `default` vs matrix vs `rules:variables`, with positions. Runtime sources (project/group/instance variables) are explicit inputs to the simulation, labelled as such. |
| Why is this job included or excluded? | Not provenance of a value but of a *decision*: see §5. |
| Which include introduced this configuration? | `includes --why <path>` or the include chain of the node's leaves. |
| Why does this configuration fail validation? | Each diagnostic carries the failing node's derivation; see [architecture.md](architecture.md#6-diagnostics). |

## 5. Decision records

Rule evaluation (`workflow:rules`, job `rules`, `include:rules`, `only/except`) does not
produce values, it produces decisions. Each evaluation emits a `Decision`:

```go
type Decision struct {
    Subject  Path          // workflow, jobs.build, include[2]
    Outcome  string        // included / excluded / when:manual … / undecided / failed
    Default  bool          // nothing was written to decide: no rules, or the default only
    Matched  *int          // index of the matching rule, nil when none matched
    Clauses  []ClauseTrace // per-clause result: if (variable values read, comparisons made), changes (files matched), exists (files matched)
    Context  ContextRef    // which evaluation context values were read, and where they came from
    Pos      Pos           // position of the matching rule
}
```

`ClauseTrace` records the variables an `if:` expression read and their values, so
"why was this job excluded?" is answerable as "rule 2 (`.gitlab-ci.yml:41`) matched:
`$CI_PIPELINE_SOURCE == "merge_request_event"` was false because `CI_PIPELINE_SOURCE=push`
(from `--context push.json`)".

A decision is `undecided` when a clause reads a fact the context does not give, and `failed`
when GitLab raises an error while it evaluates the rules; in both, no rule matched and the
last clause traced is the cause. For `workflow:rules` GitLab drops the error and filters the
pipeline, so that decision is `excluded`, and its last clause still gives the error. So a clause's result is `true`, `false` or `undecided`, and
a variable read is `defined`, `undefined` or `unknown` (one GitLab sets and the context does
not give). Neither is a boolean: "not known" cannot be read as "no". A clause gives a reason
when its result does not follow from the variables and files it lists (no diff, an empty
diff, the comparison limit), and a variable read lists the definitions it shadowed, highest
precedence first. The trace of an `if` also lists each comparison it evaluated, with both
operands and the result, so that `$A == "x" && $B == "y"` says which half was false
([ADR-0015](decisions/0015-decision-records-can-be-undecided.md)).

## 6. Values GitLab adds that are not in the repository

Some configuration is injected server-side and never appears in any repository file:
EE pipeline execution policies, scan execution policies, security scan profiles, the
instance-wide required template, dependency firewall wrappers
(`ee/lib/ee/gitlab/ci/config_ee.rb`). The tool cannot reproduce these offline and must not
pretend to. When such data enters through a recorded GitLab result (differential testing, or a
future "import GitLab result" mode), it is labelled `policy-inject` with no source position,
so the tool says "GitLab added this; it is not defined in your repository" instead of
inventing an origin.

A user can also record the content in an injection file (`--injections`,
[CLI reference](../reference/cli.md#recorded-injections)). The tool merges it at stage 5b by
its own rule, not verified against GitLab, and labels each value `policy-inject` with the
injection's kind and source.

## 7. Paths

A `Path` is a list of segments (map key or sequence index). It renders in three forms:

- GitLab form, for parity with GitLab messages: `jobs:build:script` / `build job` (see
  [research/entries.md](research/entries.md) for how GitLab builds error prefixes);
- JSON Pointer, for machine output: `/build/script/0`;
- dotted, for CLI arguments: `build.script[0]`.

Paths are not identities: a job's path changes under `parallel:matrix` expansion
(`build` → `build: [aws]`). Identity lives in the `Node`/`Derivation` pointers; paths are
just how users name things.

## 8. Cost

Recording is not optional — there is no "fast mode" without provenance — because two
code paths would drift and the derivation DAG is cheap: one small struct per *changed* node.
The [benchmarks](testing.md#71-budgets) must confirm that a large real-world configuration (hundreds of jobs,
tens of includes) resolves with full provenance in well under a second; if not, the
optimisation target is allocation in merge operations, not dropping provenance.

## 9. Output

- Human: `trace` renders the derivation DAG as an indented tree, leaves first-class
  (`file:line:col`), with overrides shown as `overrides:` lines (see README for an example).
- JSON: every value in `dump --provenance` carries a `"$prov"` id; derivations are emitted
  once in a top-level table keyed by id, and documents/include edges in another, so output
  stays linear in size and is easy to post-process.
- Determinism: ids are assigned in a deterministic traversal order; output never depends on
  Go map iteration order, wall clock, or network timing.
