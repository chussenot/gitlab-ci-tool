---
title: "Architecture"
description: "Processing stages, packages, data model, diagnostics and CLI, and where the design departs from the initial brief."
audience: contributors
---

# Architecture

> Status: **design, partly built**. Stages 1-8 (load and interpolate, include, extends,
> reference, edge stages, entries, normalisation, logical checks), the lockfile and its
> sources, `simulate`, `prov`, `tree`, `diag`, `render`, `explain` and the commands in the
> [command line reference](../reference/cli.md) exist. Where a sketch below differs from the code, the code is right and the
> section says so. The research behind each choice is in [research/](research/index.md); decisions are in [decisions/](decisions/index.md).
> The order of work is in [implementation-plan.md](implementation-plan.md).

`gitlab-ci-tool` reproduces how GitLab turns `.gitlab-ci.yml` and everything it includes into
a validated configuration, and records how every value got there. It runs offline, gives
the same output for the same input, and does not run pipelines.

## 1. Principles that shape the design

1. **Mirror GitLab's stage boundaries, not an idealised pipeline.** GitLab has eight ordered
   stages with different error behaviour
   ([research/processing-pipeline.md](research/processing-pipeline.md)). Each becomes one Go
   package, with an upstream map back to the Ruby files
   ([ADR-0002](decisions/0002-traceable-go-reimplementation.md)).
2. **Provenance is a property of the data, not a component.** Every value node carries a
   derivation from the moment it is parsed. Query code (`explain`, `trace`) only reads it
   ([ADR-0003](decisions/0003-provenance-carrying-value-tree.md), [provenance.md](provenance.md)).
3. **Two views of diagnostics.** The *GitLab view* is exactly what GitLab would report and is
   the only thing compared in compatibility tests. The *extended view* adds what GitLab hides
   ([ADR-0006](decisions/0006-dual-diagnostics-model.md)).
4. **All external state is explicit.** One interface performs I/O; network access is off by
   default; external includes are pinned in a lockfile
   ([ADR-0005](decisions/0005-explicit-external-resolution.md)).
5. **One pinned GitLab version per release line**, with explicit feature flags and
   instance settings ([ADR-0007](decisions/0007-pin-upstream-gitlab-version.md)).
6. **Configuration processing and pipeline simulation are separate.** The engine needs no
   runtime context; `simulate` does, and takes it explicitly
   ([ADR-0009](decisions/0009-scope-config-processing-vs-pipeline-simulation.md)).
7. **Unsupported means said, not guessed.** When the tool meets a feature it does not
   implement, it emits a diagnostic and marks the result incomplete. It never approximates
   silently.

## 2. Challenges to the proposed architecture

The brief proposed six components: Parser, Resolver, Composer, Validator, Provenance engine,
Diagnostics engine. The research supports most of the intent but not that split.

| Brief | What GitLab actually does | Design here | Evidence |
|---|---|---|---|
| A **Composer** applies `default`, inheritance and normalisation before a **Validator** runs | `default:` inheritance happens *inside* the validated Entry tree, by sharing already-validated entry objects. Errors in `default:` are therefore duplicated once per job; `default:timeout` is ignored unless a feature flag is on; `key: null` inherits but `[]` blocks. Doing inheritance before validation produces different errors. | `default:` and `inherit:` live in the `entry` stage, implemented as GitLab does | [processing-pipeline.md §3.6](research/processing-pipeline.md#36-entry-tree-validation-and-composition-are-one-step-in-gitlab), [entries.md](research/entries.md) |
| **Validator** is one component | Validation is split across three places with different semantics: loader and include errors (raise, one error); Entry tree (collect all, but a node invalid at construction hides its children's errors); logical validation (raise at first). | Validation is a responsibility of each stage, reported through `diag` | [processing-pipeline.md §4](research/processing-pipeline.md#4-error-semantics-summary) |
| **Parser** is a YAML parser | GitLab splits the raw text with a regex before parsing, resolves YAML 1.1 (Psych), applies non-standard merge-key rules and interpolates `$[[ inputs ]]` per file before includes are merged. No Go library does this. | `yamlx` (libyaml port + Psych-compatible constructor) and `interp` | [ADR-0004](decisions/0004-yaml-parsing-layer.md), [yaml-and-interpolation.md](research/yaml-and-interpolation.md) |
| **Resolver** fetches includes | Include resolution depends on Gitaly, the CI/CD Catalog, permissions, an HTTP cache and server variables. "Offline" needs a lockfile, not just a resolver. | `source` (explicit sources + lockfile) and `include` (GitLab's mapper and merge order) | [ADR-0005](decisions/0005-explicit-external-resolution.md), [includes.md](research/includes.md) |
| **Provenance engine** | GitLab discards positions at the first step (Psych returns plain hashes). Provenance cannot be reconstructed afterwards; every transformation must produce it. | A data model (`prov`, `tree`) plus a query package (`explain`) | [provenance.md §1](provenance.md#1-why-provenance-cannot-be-bolted-on) |
| **Diagnostics engine** | GitLab's messages are exact strings, lowercased, with array indexes dropped and no positions. Compatibility needs those strings; usability needs much more. | `diag` model with a GitLab view and an extended view | [ADR-0006](decisions/0006-dual-diagnostics-model.md) |
| Validate rules and variable usage | `rules`, `workflow`, `only/except` and variable precedence are evaluated during pipeline creation, against runtime context (branch, diff, variables). | Separate `simulate` command with an explicit context | [ADR-0009](decisions/0009-scope-config-processing-vs-pipeline-simulation.md) |
| GitLab's JSON schema as a reference | `ci.json` is an editor aid. GitLab's backend rejects 17 of the schema's 35 positive fixtures. | Not a validity source. Used only for keyword descriptions. | [oracles-and-prior-art.md §3b](research/oracles-and-prior-art.md#3b-the-json-schema-and-its-fixtures) |
| Roadmap by layer (parser, then resolver, …) | Each layer can only be checked against GitLab at an observation point. The first one GitLab exposes is `merged_yaml`, after stages 1–5. | Vertical slices, each ending at an oracle observation point | [implementation-plan.md](implementation-plan.md) |

## 3. Processing stages

The engine runs GitLab's stages in GitLab's order. Each stage is a pure function from an
immutable tree to an immutable tree, plus diagnostics.

```
            ┌────────── engine.Run ──────────────────────────────────────────────────────────────┐
 Request ─▶ │ [1 load] ─▶ [2 include] ─▶ [3 extends] ─▶ [4 reference] ─▶ [5 edge stages]           │
            │  yamlx       include         extends        reference         edgestages            │
            │  interp      source, rules                                         │ snapshot "merged" │
            │                                                                    ▼  = GitLab merged_yaml
            │                               [6 entry] ─▶ [7 normalize] ─▶ [8 logic] ─▶ Result       │
            │                               entry/keyword  normalize        logic                  │
            └───────────────────────────────────────────────────────────────────────────────────────┘
                     simulate.Run(Result, Options) ─▶ workflow rules ─▶ job rules ─▶ pipeline plan
```

| # | Stage | Package | GitLab counterpart | Output | GitLab error mode | Our recovery | `dump --stage` |
|---|---|---|---|---|---|---|---|
| 1 | Load | `yamlx`, `interp` | `Yaml::Loader`, `MultiDocYaml`, `Psych.safe_load`, `Interpolation::Interpolator` | one tree per document | raise, one error | none for the failing document; other documents continue | `loaded` |
| 2 | Include | `include`, `source`, `rules` | `External::Processor`, `Mapper`, `File::*` | merged tree without `include:`; document graph | raise, one error | skip the failing include, continue | `included` |
| 3 | Extends | `extends` | `Extendable` | jobs with bases merged; `extends:` kept | raise, one error | drop the broken edge, continue | `extended` |
| 4 | Reference | `reference` | `Yaml::Tags::Resolver` | tree without `Reference` nodes | raise, one error | replace with `null`, continue | `referenced` |
| 5 | Edge stages | `edgestages` | `Stages#inject_edge_stages!` | `stages:` wrapped in `.pre`/`.post` | none | – | `merged` |
| 5b | Server injection | `inject` | EE `ConfigEE#build_config` (policies, required template) | tree with recorded injections | raise | – | `injected` |
| 6 | Entry | `entry`, `entry/keyword` | `Entry::Root#compose!` | typed configuration: jobs, stages, workflow, variables; `default:` inherited, values normalised, implicit defaults added | collect all, with gating | none needed | `composed` |
| 7 | Normalize | `normalize` | `Config::Normalizer` | `parallel` and `parallel:matrix` expanded; `needs` and `dependencies` rewritten | one joined error | – | `normalized` |
| 8 | Logic | `logic` | `YamlProcessor#run_logical_validations!`, DAG check | – | raise at first | continue, as extended diagnostics | – |

Notes:

- **Snapshot `merged`** is the same observation point as GitLab's `merged_yaml` (CI Lint).
  This is why the first vertical slice ends there: it can be compared exactly with GitLab.
- **Stage 1 runs per document**, inside stage 2's recursion, exactly as in GitLab: each
  included file is loaded and interpolated with its own inputs before it is merged.
- **Stage 5b is not reproduced.** Server-side injections (pipeline execution policies, scan
  execution policies, required instance templates) depend on instance and group
  configuration. They can be supplied as a recorded injection file and appear in provenance
  as `policy-inject`. Without that file the tool states that injections were not applied.
  With it, the tool merges the content by its own rule, which is not verified against GitLab
  ([CLI reference](../reference/cli.md#recorded-injections)).
- **Recovery** only changes the extended view. Once a stage has recorded a fatal GitLab-view
  error, every later diagnostic is marked `reported_by_gitlab: false`.
- **Lint and pipeline modes.** Pipeline creation wraps the root file in a synthetic
  `include: [{local: .gitlab-ci.yml}]`, which changes error prefixes and include counting
  ([processing-pipeline.md §6](research/processing-pipeline.md#6-two-entry-points-two-slightly-different-behaviours)).
  `--mode lint|pipeline` selects which behaviour to reproduce; the default is `pipeline`,
  because that is what users see when a pipeline fails to start.

## 4. Package structure

Go module `github.com/chussenot/gitlab-ci-tool`. Everything is under `internal/` until the
data model has proved itself (see §9).

```
cmd/gitlab-ci-tool/          main: flag parsing delegated to internal/cli
internal/
  cli/                       commands, global flags, exit codes
  engine/                    stage orchestration, Request/Result, recovery, GitLab view
  prov/                      Pos, Span, DocID, Path, Stage, Op, Derivation, Decision
  tree/                      immutable ordered value tree; Node, Map, Seq; DeepMerge (ActiveSupport semantics)
  diag/                      Diagnostic, code registry, severities, GitLab view
  yamlx/                     MultiDocYaml split, Psych constructor, symbolisation, limits, Psych-format errors
    libyaml/                 vendored libyaml port (MIT), events + marks with byte offsets
  interp/                    spec: header, inputs, $[[ ]] interpolation and functions
  inputs/                    Ci::Inputs::Builder: input types, coercion, options and regex, for spec:inputs and job inputs
  source/                    Resolver interface; worktree, gitrepo, templates, lock, http, gitlab; lockfile
  include/                   mapper (normalize, rules filter, expand, match, verify), recursion, limits, merge order, graph
  extends/                   extends resolution
  reference/                 !reference resolution
  edgestages/                .pre/.post injection
  inject/                    recorded server-side injections (later)
  entry/                     Entry framework: node kinds, validators, :new/:composed passes, gating, inheritance
    keyword/                 one file per GitLab keyword entry (root, jobs, job, bridge, image, cache, rules, …)
  jsonschema/                json_schemer subset and the vendored GitLab schemas (run, executor_opts, kubernetes)
  normalize/                 parallel / parallel:matrix expansion
  logic/                     logical validations, DAG cycle detection
  expr/                      CI expression language (rules:if): lexer, parser, evaluator, Ruby truthiness
  vars/                      variable collections, expansion, ordering, precedence
  rules/                     rule clauses: if, changes, exists, variables; only/except
  evalctx/                   evaluation context: variables, project, ref, SHA, diff, settings, feature flags
  gitlabversion/             the pinned GitLab version, feature-flag defaults, settings defaults, limits
  rubycompat/                exact ports of hidden Ruby dependencies
    fnmatch/                 File.fnmatch with PATHNAME|DOTMATCH|EXTGLOB
    duration/                ChronicDuration
    untrusted/               Gitlab::UntrustedRegexp (RE2 /re/flags syntax)
    inspect/                 Ruby to_s / inspect formatting used by interpolation
    rstr/                    String and Symbol inspect, Float to_s, below tree
  explain/                   provenance queries: origin, trace, why-not, include chain
  simulate/                  pipeline-creation simulation: workflow:rules, job rules, only/except, needs
  render/                    text, JSON, GitLab-Lint JSON, deterministic YAML emitter
  compat/                    replays the recorded compatibility cases (test support)
  invariants/                provenance, determinism and erasure invariants on engine runs; config generator, fuzz target (test support)
testdata/
  compat/                    differential fixtures (txtar) with recorded GitLab results
  corpus/                    real-world configurations
tools/
  oracle/                    tier-1 oracle: GitLab's Ruby, run outside Rails (grows from oracle-spike)
  oracle-spike/              Phase 0 spike (research, to be retired)
  yaml-divergence/           Phase 0 YAML experiment (research, to be retired)
  upstream/                  upstream map drift check
  compatgen/                 generates the matrix in gitlab-compatibility.md
  difffuzz/                  differential fuzzing against the oracle
docs/upstream-map.yaml       Go package/file → GitLab files at the pinned commit
```

### 4.1 Dependency rules

Packages form layers; a package may import only packages in lower layers.

```
L5  cli
L4  explain · render · simulate
L3  engine
L2  include · extends · reference · edgestages · inject · entry/keyword · normalize · logic · interp
L1  source · rules · entry · expr · inputs · vars · yamlx
L0  prov · tree · diag · evalctx · gitlabversion · rubycompat/* · yamlx/libyaml · jsonschema · sanitize
```

- `prov` imports nothing from this module. `tree` imports `prov` and `rubycompat/rstr` (Ruby's String and Symbol inspect and Float to_s, which its Ruby `to_s`/`inspect` of keys needs). `diag` imports `prov`.
- Only `source` performs I/O. A test enforces this by scanning imports for `os`, `net`,
  `os/exec` outside `source` and `cli`.
- Only `engine` knows the stage order. Stage packages do not import each other. `include`
  loads each fetched document through a `Loader` interface that `engine` implements with
  `yamlx` (stage 1 runs inside stage 2's recursion, as in GitLab), so `include` does not
  import `yamlx`. The layering test allows one L2-to-L2 edge, `include` to `interp`, for
  interpolating each document once `interp` exists; nothing uses it yet.
- `entry/keyword` mirrors `lib/gitlab/ci/config/entry/` one file per class, so each Go file
  has an upstream counterpart in `docs/upstream-map.yaml`. A second L2-to-L2 edge, `include`
  to `entry/keyword`, lets `include` validate `include:rules` with `Entry::Include::Rules`
  while it maps an include list, as `External::Rules` does before `Config` composes the root.
- `inputs` is L1 because two stage packages run `Ci::Inputs::Builder`: `interp` on
  `spec:inputs` and `entry/keyword` on a job's `inputs:`. It imports L0 only.

## 5. Core data model

The provenance concepts are specified in [provenance.md](provenance.md). This section fixes
how they map to Go. The sketches are binding on shape, not on field names.

### 5.1 Positions and documents (`prov`, `source`, `include`)

```go
package prov

type DocID uint32

// Pos is where a token was written. Line and Col are 1-based; Col counts Unicode code
// points, as libyaml and Psych do. Offset is a 0-based byte offset into the document.
type Pos struct {
    Doc    DocID
    Line   int32
    Col    int32
    Offset int32
}

type Span struct{ Start, End Pos }
```

```go
package source

type Document struct {
    ID       prov.DocID
    Kind     Kind      // root, local, project, remote, template, component, artifact, inline, injected
    Location string    // as GitLab names it in include metadata
    Display  string    // path relative to the working directory
    Project, Ref, SHA string
    Digest   [32]byte  // sha256 of the exact bytes parsed
    Pieces   []Piece   // MultiDocYaml pieces: byte offset and line of each, for GitLab's piece-relative error lines
    Bytes    []byte
}
```

```go
package include

// Edge records why a document is part of the configuration (provenance.md §2.2).
type Edge struct {
    Parent   prov.DocID
    Child    *prov.DocID     // nil when include:rules excluded it
    Entry    prov.Span       // the include item in the parent
    Index    int             // position in the parent's include list (merge order)
    Expanded *Expansion      // wildcard or variable expansion: pattern and result
    Rules    *prov.Decision  // include:rules outcome
    Inputs   *tree.Node      // include:inputs, with its own provenance
}

type Graph struct {
    Docs  []*source.Document // index = DocID
    Edges []Edge             // in GitLab processing order
}
```

`provenance.md` describes `Document.IncludedBy`. In Go, the edges live in `include.Graph`
so that `prov` and `source` stay below `tree` in the dependency order.

### 5.2 Values (`tree`)

```go
package tree

type Kind uint8

const (
    Null Kind = iota
    Bool
    Int     // int64, or *big.Int when Psych would produce a Bignum
    Float   // float64, including ±Inf and NaN
    Str
    Sym     // Ruby Symbol; keys become Sym when GitLab symbolises them
    Bytes   // !!binary (ASCII-8BIT string in Ruby)
    Seq
    Map
    Ref     // unresolved !reference; exists only before stage 4
    Tmpl    // string with $[[ ]]; exists only inside stage 1
)

type Node struct {
    kind  Kind
    // scalar payload, sequence items or map, by kind
    span  prov.Span          // zero for values synthesised by GitLab (implicit defaults)
    tag   string             // explicit tag as written (!reference, !!str, …)
    style Style              // plain, single, double, literal, folded, flow
    deriv *prov.Derivation   // never nil
}

// Map preserves insertion order, as Ruby hashes do. Keys are Nodes: they keep their Ruby
// type (Int, Bool, Null, Seq…), their own position and their own derivation.
type Map struct {
    entries []Entry
    index   map[keyID]int   // keyID = kind + canonical value: 1, "1" and :"1" are distinct
}

type Entry struct{ Key, Value *Node }
```

Rules:

- **Immutable after construction.** Stages build new maps with a `Builder` and freeze them;
  unchanged subtrees are shared by pointer, so their provenance is kept for free.
- **No Go `map` holds configuration data.** Order is observable in GitLab (job order, merge
  precedence, `merged_yaml`).
- **Aliases share nodes.** An alias use site produces a thin node pointing at the anchored
  value with an `alias` derivation. Alias bombs stay cheap, as in Ruby.
- **`default:` inheritance does not use `DeepMerge`.** GitLab's inheritance is shallow and by
  shared object ([processing-pipeline.md §3.6](research/processing-pipeline.md#36-entry-tree-validation-and-composition-are-one-step-in-gitlab)):
  a key the job sets replaces the default's whole value. `DeepMerge` serves includes and
  `extends`; `default:` belongs to stage 6 (the `entry` stage, built in slice 2).
- **Keys are typed nodes**, not strings plus a position: see the correction in
  [ADR-0003](decisions/0003-provenance-carrying-value-tree.md#correction-2026-12-17).
- **`tree.DeepMerge`** reproduces ActiveSupport `deep_merge`: maps merge recursively,
  everything else replaces, a key keeps its first position and takes the last value. The
  merged node's derivation lists both inputs, and the losing value goes into `Shadowed`.
- **Typed views are projections.** `entry/keyword` produces typed structs (`Job`, `Image`,
  `Rules`, …) whose fields point back at tree nodes. They never replace the tree.

### 5.3 Derivations (`prov`)

```go
package prov

type Derivation struct {
    Op       Op            // parse, coerce, alias, yaml-merge, duplicate-key, interpolate, include-merge,
                           // input-default, override, extends, reference, flatten, inject, default, inherit-variables,
                           // normalize, matrix-expand, policy-inject (provenance.md §3)
    Stage    Stage
    Pos      *Span         // syntactic site, when there is one (the code stores it by value: Pos() (Span, bool))
    Inputs   []*Derivation // contributing values
    Shadowed []*Derivation // values this one replaced
    Detail   Detail        // op-specific: extends chain, reference path, include index, matrix row…
}
```

`Detail` implementations hold only positions, paths, strings and derivation pointers, never
tree nodes, so `prov` stays at the bottom of the dependency graph.

### 5.4 Paths

`prov.Path` is a sequence of typed segments (key or index). It renders in three forms
([provenance.md §7](provenance.md#7-paths)): GitLab's (`jobs:build:rules:rule`, indexes
dropped), JSON Pointer (`/build/rules/0/if`) and dotted (`build.rules[0].if`). Error text
uses the GitLab form; our output and queries use the dotted form.

### 5.5 Engine API

The first sketch of this API had a `Request` and a `Result` with a map of snapshots. What
was built, in `internal/engine`:

```go
package engine

type Options struct {
    Entry    string               // root file, relative to the repository root; "" = .gitlab-ci.yml
    Mode     Mode                 // ModePipeline (zero value) or ModeLint
    Resolver source.Resolver      // the only way documents are read; required
    Context  *evalctx.Context     // nil means evalctx.New()
    Profile  gitlabversion.Profile // limits and settings; overrides Context.Profile when set
    Stop     prov.Stage           // last stage to run; StageNone runs every stage implemented
    Instance include.Instance     // identity written into include metadata
}

type Snapshot struct {
    Stage prov.Stage
    Root  *tree.Node
}

type Result struct {
    Snapshots []Snapshot          // after each stage that ran, in stage order
    Registry  *source.Registry    // every document read, indexed by DocID
    Graph     *include.Graph      // nil when Stop is StageLoaded
    Diags     *diag.List          // in GitLab's evaluation order, with the GitLab-view marks
    Last      prov.Stage          // the last stage that ran
    Complete  bool                // false after an unsupported feature, an unreadable source or an internal error
    ExitCode  int                 // the verdict of the stages that ran
}

func Run(ctx context.Context, opts Options) *Result
func (r *Result) Snapshot(s prov.Stage) (*tree.Node, bool)
func (r *Result) Failed() bool    // a stage 1-5 error is in the GitLab view
func (r *Result) Merged() *tree.Node // GitLab's merged_yaml tree; nil after an error
```

`Snapshots` is a slice, not a map, so its order is the stage order and nothing ranges over a
map. There is no `Keep`: every snapshot is kept, because stages share subtrees. The typed
`Config` and the normalised `Jobs` of the first sketch arrive with stages 6 and 7.

`Run` reads no clock, no environment and no global state. Everything that GitLab would read
from the server is in `Options`.

## 6. Diagnostics

### 6.1 Model

```go
package diag

type Diagnostic struct {
    Code      Code             // e.g. EXT002
    Severity  Severity         // error, warning, info
    Stage     prov.Stage
    Message   string           // our wording
    GitLab    string           // exact GitLab message when GitLab reports this condition, else ""
    Reported  bool             // part of the GitLab view (reported_by_gitlab)
    Certain   bool             // false if an unsupported feature or missing source precedes it in GitLab's order
    Path      prov.Path
    Span      *prov.Span
    Related   []Related        // other definitions, the extends chain, the include chain
    Deriv     *prov.Derivation // derivation of the offending value
    Fixes     []Suggestion
}
```

A crash of GitLab (a Ruby error nothing rescues: `INC022`, `INC027`, `INC029`, `INC030`, `INC031`,
`INP017`, `KEY018`, `KEY019`, `LOG017`, `YAML011`) is the
exception in every stage: pipeline creation then has its catch-all error alone, so `List`
takes back what it had recorded in the GitLab view. The CI Lint has no result there, so in
lint mode `List` records the crash as `TOOL001`; it does so too for a message the CI Lint cannot
write as JSON (`List.CheckLintAnswer`, and `List.AnswerNotJSON` for the jobs of
`check --format gitlab`).

`Certain` makes incomplete analysis honest. GitLab stops at the first fatal error in stages
1–4, so an error found *after* a part we could not process might not be the error GitLab
reports. Diagnostics after the first unsupported point are reported, but marked uncertain.

### 6.2 Codes

A code is a stage mnemonic plus three digits. Codes are never reused or renumbered; retired
codes stay reserved. The registry is a Go table in `internal/diag` from which
[`docs/reference/diagnostics.md`](../reference/diagnostics.md) is generated
(`mise run diag-docs`).

| Mnemonic | Stage | Examples |
|---|---|---|
| `YAML` | load | syntax error, `Invalid configuration format`, size and depth limits, unspecified class |
| `INP` | load (interpolation) | unknown input, wrong input type, interpolation function errors, header errors |
| `SRC` | sources | file not found in source, lockfile mismatch, network disabled |
| `INC` | include | invalid include, limit of 150 exceeded, duplicate wildcard match, rules errors |
| `EXT` | extends | unknown base, circular dependency, nesting too deep, invalid base |
| `REF` | reference | unknown reference path, nesting too deep, invalid path |
| `KEY` | entry | unknown keys, wrong types, unclassifiable job, `default`/top-level conflict |
| `NRM` | normalize | parallel and matrix errors |
| `LOG` | logic | undefined stage, `needs` and `dependencies` errors, cycles |
| `RUL` | simulate | rule evaluation errors, expression syntax |
| `LINT` | any | extended-view findings GitLab does not report: duplicate keys, `$[[ ]]` without a header, overridden values, unreachable jobs |
| `TOOL` | any | unsupported feature, internal error |

### 6.3 GitLab message fidelity

GitLab's message text is reproduced exactly, including its quirks: the whole Entry message
is lowercased (job names included), array indexes are dropped from locations, errors are not
de-duplicated, `default:` errors repeat once per job. These are properties of the GitLab
view only. The extended view keeps original case, indexes and positions, and de-duplicates.

## 7. Command line

All commands work offline by default, produce identical output for identical input, and
accept `--format text|json`. JSON output is versioned (`"schema": "gitlab-ci-tool/v1"`).

| Command | Purpose |
|---|---|
| `check [FILE]` | Validate. Prints the GitLab view, then the extended view. `--format gitlab` prints the CI Lint API JSON (`valid`, `errors`, `warnings`, `merged_yaml`, `includes`), so it can replace an API call in CI. |
| `explain PATH` | Explain one value: `explain build.image`, `explain build.script[1]`. Prints the final value, where it was written, how it got there and what it overrode. |
| `trace --job NAME` | Full derivation of one job, key by key (the example in the brief). |
| `includes` | Include graph: `--format tree|dot|json`, including includes skipped by `include:rules` and why. |
| `dump --stage STAGE` | The tree after a stage: `loaded`, `included`, `extended`, `referenced`, `merged`, `composed`, `normalized`. `--provenance` annotates each value. |
| `diff A B` / `diff --rev A..B` | Semantic diff of the composed configuration between two files or two git revisions, job by job, with the provenance of each changed value. Intended for merge request review of shared templates. |
| `lock` | Resolve external includes (with `--allow-network`) and write `.gitlab-ci-tool.lock`. |
| `simulate --context FILE` | Evaluate `workflow:rules`, job rules, `only`/`except` and `needs` against an explicit context: which jobs GitLab would create and why. |
| `explain --why-not JOB --context FILE` | The whole decision that leaves one job out of that pipeline, or keeps it in. |
| `record-context` | In a CI job: write the context file of its pipeline from the job's environment. The only command that reads the environment, but for the token of `lock`. |
| `version` | Tool version and the pinned GitLab version, edition and feature-flag profile. |

Global flags: `--mode pipeline|lint`, `--context FILE`, `--feature-flag NAME=BOOL`,
`--setting NAME=VALUE`, `--allow-network`, `--locked`, `--offline`, `--format`,
`--debug-stages`.

Exit codes for `check`:

| Code | Meaning |
|---|---|
| 0 | Valid, and the analysis was complete |
| 1 | Invalid: at least one certain GitLab-view error |
| 2 | Incomplete: no certain error, but an unsupported feature or unavailable source prevented a full analysis |
| 3 | Usage error or internal error |

What the commands print today is in the [command line reference](../reference/cli.md) and
the [first tutorial](../tutorials/first-provenance.md). `check --format gitlab` and `where-used LOCATION` were added after the first sketch above;
`check` exits 0 only when stages 1 to 8 ran and nothing was left unchecked.
`--allow-network` is a flag of `lock` only; `--context` is read by every configuration
command, for the variables, inputs and changed paths that include processing needs;
`simulate` and `explain --why-not` require it.

## 8. Cross-cutting concerns

**Determinism.** No Go map iteration in output paths; ordered maps everywhere; document IDs
assigned in GitLab's processing order; no timestamps in output; JSON with a fixed key order.
A test runs every compatibility case twice, with a shuffled `GOMAXPROCS`, and compares bytes.

**Limits.** GitLab's limits are enforced with GitLab's messages: YAML size and depth, total
included size, 150 includes, a chain of at most 11 `extends`, 10 levels of nested `script` arrays,
interpolation blocks and node counts, the 99-token expression limit. Values come from `gitlabversion`, and can be overridden with `--setting`
where GitLab makes them instance settings.

**Performance.** Structural sharing keeps memory proportional to change. The budget is less
than 2× the cost of an implementation without provenance, measured on the template corpus
([testing.md §7](testing.md#7-performance)). There is no "fast mode without provenance":
two code paths would diverge.

**Security.** Configuration content is untrusted input. The YAML layer enforces size, depth
and alias-expansion limits before allocation; regular expressions use RE2 semantics
(linear time); network access requires an explicit flag; the HTTP source refuses redirects
to other hosts and private address ranges unless allowed.

**Observability.** `--debug-stages` prints per-stage timings and node counts to stderr.
Nothing is sent anywhere.

## 9. Public API

None for 1.0: all packages are under `internal/`
([ADR-0016](decisions/0016-no-public-go-api-for-1-0.md), which also says when to reopen the
question). Other programs run the command and read its
[JSON outputs](../reference/output-formats.md). The likely consumers of a Go API are a
language server (positions and provenance make go-to-definition and hover exact), policy
tools, and template catalogue tooling.

## 10. Upstream traceability

`docs/upstream-map.yaml` lists, for each Go file, the GitLab files and line ranges it
reproduces at the pinned commit. On a re-pin, `tools/upstream` lists every mapped upstream
file that changed, which becomes the review checklist for the new version
([ADR-0007](decisions/0007-pin-upstream-gitlab-version.md)). The map is introduced with the
first code.
