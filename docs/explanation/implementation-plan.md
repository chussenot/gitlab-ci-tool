---
title: "Implementation plan"
description: "Package structure, core data models, processing stages and the vertical slices, starting with local composition with provenance."
audience: contributors
---

# Implementation plan

> Status: **slices 0 to 5 are built and closed; slice 6 is being built**.
> See [section 3.7](#37-status) and [section 4](#4-later-slices). The rest is proposed. Architecture: [architecture.md](architecture.md).
> Testing: [testing.md](testing.md). Compatibility status: [gitlab-compatibility.md](../reference/gitlab-compatibility.md).

## 1. Approach: vertical slices that end at an oracle observation point

The brief's roadmap orders work by layer: parser, then resolver, composer, validator,
provenance. Each layer would be finished long before anything could be compared with GitLab,
because GitLab exposes its intermediate results only at a few points. This plan keeps the
same end state but orders the work by **vertical slice**. Each slice goes from bytes to CLI
output, with provenance, and ends at a point where the tier-1 oracle
([ADR-0008](decisions/0008-oracle-strategy.md)) can check it.

| Observation point | GitLab surface | Stages covered | First slice |
|---|---|---|---|
| **O1** `merged_yaml` + first fatal error | `Gitlab::Ci::Config#to_hash`, CI Lint `merged_yaml` | 1–5 | 1 |
| **O2** Entry errors and warnings, `stages`, composed jobs | `Config#errors`, `#warnings`, `#jobs`, `#stages_value` | 6 | 2 |
| **O3** Normalised jobs and logical errors | `YamlProcessor#execute` → `Result#builds`, `Result#errors` | 7–8 | 3 (the logical errors of the core keywords: 2) |
| **O4** Which jobs a pipeline would create | `CreatePipelineService` dry run (tier 2, Docker), or a Ruby oracle extended to the seed chain | simulate | 5 |

Rules for every slice:

- A feature counts as implemented only through fixtures that pass against recorded GitLab
  results ([testing.md §2.4](testing.md#24-the-compatibility-matrix-is-generated-not-asserted)).
- Features outside the slice produce a `TOOL` diagnostic and make the result incomplete
  (exit 2). They are never approximated.
- Provenance and diagnostics are part of each slice's definition of done, not a later phase.

## 2. Slice 0: harness first

**Goal:** record and replay GitLab results before writing engine code.

| Deliverable | Notes |
|---|---|
| Go module, `cmd/gitlab-ci-tool` skeleton, CI (`go vet`, `staticcheck`, `go test -race`) | GitHub Actions; no Ruby, Docker, network or credentials on PRs |
| Layering test | Fails if a package imports a higher layer, or if anything but `source` and `cli` imports `os`, `net` or `os/exec` ([architecture.md §4.1](architecture.md#41-dependency-rules)) |
| `tools/oracle` | Productionise [`tools/oracle-spike`](../../tools/oracle-spike/): Ruby 3.4.13 (the pinned Ruby), GitLab checkout at the pinned commit, boot through GitLab's own `fast_spec_helper` path instead of hand-written stubs, a JSON protocol (`stamp`, `valid`, `errors`, `warnings`, `merged`, `stages`, `jobs`, `includes`) |
| In-memory repository for the oracle | **New work, not in the spike.** `include:local` reads `project.repository` at a SHA; the oracle needs a stub repository backed by the fixture's files. Needed for slice 1. |
| txtar fixture runner | Replays `expected/*.json` offline; comparison policies `exact` and `category`; strict `known-differences.yaml` |
| Recorder | `tools/oracle record testdata/compat/...` writes `expected/gitlab-src@<version>-<edition>.json` |
| Matrix generator | `tools/compatgen` rewrites the generated section of [gitlab-compatibility.md](../reference/gitlab-compatibility.md) |

**Exit criteria:** 10 hand-written fixtures recorded with Ruby 3.4.13 and replayed by the runner
against an engine stub; the generated matrix lists every feature as not implemented.

**Settles:** the Psych version shipped with Ruby 3.4.13, and Ruby 3.4's `inspect` format in
messages (open items in [yaml-and-interpolation.md](research/yaml-and-interpolation.md#6-open-uncertainties-to-resolve-in-phase-1)).

## 3. Slice 1: local composition with provenance, end to end

**Goal:** for configurations made of local files, produce exactly GitLab's `merged_yaml` (or
exactly its first fatal error), and explain every value in it.

### 3.1 Scope

| Area | In | Out (→ `TOOL` diagnostic, incomplete) |
|---|---|---|
| YAML (`yamlx`) | Vendored libyaml port; `MultiDocYaml` split and header rule; Psych YAML 1.1 scalars; anchors, aliases, Psych merge keys; duplicate keys; typed keys and symbolisation; `!reference` tag; raw size and depth limits; Psych-format errors (compared by category and position) | Exact "parsed YAML is too big" (approximated, flagged uncertain) |
| Header and inputs | Detect a `spec:` header | Any file with a header (interpolation, inputs, `spec:include`) |
| Includes (`include`, `source`) | `local` in string, hash and array form; nesting; recursion with per-file loading; the 150 limit; total size limit; no de-duplication; GitLab merge order; the `include:` deletion rule; lint and pipeline modes; `local` error messages | `project`, `remote`, `template`, `component`, `artifact`; `$VARIABLES` in locations; `include:rules`; `include:inputs` |
| `extends` | Everything: multiple bases, order, nesting limit (11 `extends` accepted, 12 rejected), all error messages | – |
| `!reference` | Everything: values only, no array indexes, circular chains, not found, invalid tags, no flattening | – |
| Edge stages | `.pre` / `.post` | EE reserved policy stages |
| Provenance | `parse`, `coerce`, `alias`, `yaml-merge`, `duplicate-key`, `include-merge`, `override`, `extends`, `reference`, `inject` (edge stages) | `default`, `inherit-variables`, `normalize`, `matrix-expand`, `interpolate` |
| CLI | `dump --stage loaded|included|extended|referenced|merged [--provenance]`, `includes`, `explain PATH`, `trace --job NAME`, `check` | `diff`, `lock`, `simulate` |

In slice 1, `check` returned exit 2 (incomplete) for configurations without fatal errors,
because keyword validation (stage 6) was not implemented yet. That was deliberate: the tool
must not report "valid" for something it has not validated. Slice 2 lifts it (see
[section 4](#4-later-slices)).

### 3.2 Work breakdown, in order

1. **`prov`, `tree`, `diag` core types.** Ordered immutable map with builder; `DeepMerge`
   (ActiveSupport semantics) with derivations; `Path` in three forms; diagnostic registry.
   Unit tests, including a property test that `DeepMerge` with derivations erased equals a
   reference implementation on plain values.
2. **`yamlx/libyaml`.** Vendor the six MIT files from `go.yaml.in/yaml/v3`, add byte offsets
   to marks and export events and problem/context marks ([ADR-0004](decisions/0004-yaml-parsing-layer.md)).
   Record the upstream version in `VENDORED.md`.
3. **`yamlx` constructor.** Port `Psych::ScalarScanner#tokenize` and the `ToRuby` rules
   (tags, merge keys, duplicates, `!reference`, restricted classes). Turn the 90-input
   corpus of [`tools/yaml-divergence`](../../tools/yaml-divergence/) into `testdata/compat/yaml/`
   fixtures.
4. **`yamlx` splitter and errors.** `MultiDocYaml`, `Yaml::Result` header rule, piece-relative
   error lines, the loader's rescue table.
5. **`source.Worktree` and `include`.** Local includes only, with GitLab's mapper order
   (normalize → (rules filter: unsupported) → expand → match → verify), recursion, limits and
   merge order; `include.Graph`.
6. **`extends`**, then **`reference`**, then **`edgestages`**, each with fixtures mined from
   the matching upstream specs (`extendable_spec.rb`, `tags/resolver_spec.rb`,
   `tags/reference_spec.rb`, `stages_spec.rb`).
7. **`engine`.** Stage orchestration, recovery mode, the GitLab view, `Certain` marking,
   snapshots.
8. **`render`.** Deterministic YAML and JSON emitters for dumps; text rendering of
   derivations.
9. **`explain` and `cli`.** `explain`, `trace`, `includes`, `dump`, `check`; CLI golden tests.
10. **Invariants, determinism, benchmarks.** Erasure equivalence, completeness, position
    soundness, override correctness ([testing.md §4](testing.md#4-provenance-testing));
    byte-identical double runs; baseline benchmarks on the template corpus.

### 3.3 Fixtures

| Source | Approximate count |
|---|---|
| YAML corpus from `tools/yaml-divergence` (positive and error cases) | 90 |
| Upstream specs: `multi_doc_yaml_spec`, `loader/yaml_spec`, `extendable_spec`, `tags/*_spec`, `external/processor_spec` (local cases) | 60 |
| Hand-written: include merge order, `include:` deletion rule, lint vs pipeline mode, the brief's three-file example | 20 |
| GitLab's own templates (`lib/gitlab/ci/templates/**`, 134 files), compared on `merged` | 134 |

### 3.4 Definition of done

- Every slice-1 fixture passes against recordings made with the tier-1 oracle at the pinned
  version, or is listed in `known-differences.yaml` with a reason.
- `merged` matches GitLab exactly, including key order, for every template that loads.
- The brief's three-file example produces the expected `trace --job build` output, and every
  value in it resolves to a source position.
- All provenance invariants hold on every fixture; double runs are byte-identical.
- The generated matrix shows `yaml.*`, `include.local.*`, `extends.*`, `reference.*` and
  `stages.edge` with their real status.

### 3.5 Why this slice first

- It crosses every layer: I/O boundary, parser, composition, provenance, diagnostics, CLI and
  oracle. Design mistakes in the data model show up here, while they are cheap to fix.
- It ends at an exact observation point (`merged_yaml`), so "compatible" is measurable from the
  first slice.
- It delivers the differentiator, cross-file provenance through includes, `extends` and
  `!reference`, before the long tail of keyword validation.
- It defers the 69 entry classes, the largest but most mechanical part of the work.

### 3.6 Risks

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| The oracle's stub repository for local includes is harder than expected (Gitaly calls, batching) | medium | blocks recording | Stub at `Gitlab::Ci::Config::External::File::Local#fetch_local_content` level first; fall back to tier-2 Docker for include cases |
| Ruby 3.4 changes Psych or `inspect` behaviour observed on 3.3 | medium | re-record | Slice 0 moves the oracle to 3.4.13 before any recording |
| The immutable tree is too slow for large configurations | low | redesign | Benchmarks in slice 1; builder pattern; sharing by pointer |
| The vendored libyaml port differs from libyaml 0.2.5 on some error paths | medium | message mismatch | The differential fuzz run is clean (slice 6): compared by exact text |

### 3.7 Status

Built: `prov`, `tree`, `diag`, `source`, `yamlx` (with the vendored libyaml port), `include`
(local only), `extends`, `reference`, `edgestages`, `entry` (stage 6, every keyword),
`jsonschema`, `normalize` (stage 7), `logic` (stage 8), `engine` (stages 1-8, recovery, the
GitLab view, `Result#builds`), `render`, `explain` and the commands `check`, `dump`, `includes`, `explain`,
`trace`, `where-used` and `version` ([reference](../reference/cli.md),
[tutorial](../tutorials/first-provenance.md)).

Slices 0 and 1 are done: the slice 1 exit gate (`gct-ze8`) closed on 2026-12-18, with
exit criteria 1 and 2 reworded (see the bead). Until slice 2 the generated matrix showed most `yaml.*`, `include.local.*` and
`extends.*` valid cases as not implemented, because a case passes only when every recorded
field is compared and a valid configuration records `valid`, `stages` and `jobs`
([testing.md §2.4](testing.md#24-the-compatibility-matrix-is-generated-not-asserted)). Slice 2
compared `valid`, `errors` and `warnings`, so those cases passed at O2; slice 3 compares
`stages` and `jobs` (O3), and a case now passes only with them. The slice 2 exit gate
(`gct-c1p`) is closed, and so is the slice 3 exit gate (`gct-o0b`).

Slice 3 closed with seven cases that stay not checked as documented limits, not as later
work: five regular expressions the tool declines to decide (`entry.regexp`: non-ASCII
capture names, more than 1,000 nested groups, very large patterns) and two cases of the
parsed-size limit (`yaml.limits.parsed-size`). The tool reports them as not checked (exit 2).

Slice 4 delivers `spec:` headers, `spec:inputs` and `$[[ ]]` interpolation (`interp`);
`include:inputs` and `spec:include`; `include:rules` (`if`, `exists`, `changes`, through
`expr`, `vars` and `rubycompat/fnmatch`) and variables in include locations, read from the
`--context` file; `include:template` from the vendored bundle; `project`, `remote` and
`component` includes read from the lockfile, which the `lock` command writes
([ADR-0014](decisions/0014-lockfile-format.md)), and `include:artifact` as GitLab's
root-pipeline error; and `diff`. A job's `inputs:` keyword is typed by the builder of
`spec:inputs` (`internal/inputs`, bead `gct-f1m.3`). Still reported as not checked (exit 2):
the `include:rules` clauses
`changes:regexp`, `exists:regexp` and `exists:project`; interpolation
under non-default feature flags; and any external include with no verified lock entry.
An include whose location uses a masked variable is never requested nor locked, and is
reported as not checked ([ADR-0014](decisions/0014-lockfile-format.md), amendment accepted
2026-12-22). `check` reports a floating component reference (`~latest`, a partial version, a
branch or an unreleased tag) with the advisory `LINT010`
([ADR-0013](decisions/0013-component-version-resolution.md)). `lock`
records a component read from the bundles of an instance, and reports it as not resolved when
the instance does not say what it bundles (`gct-f1m.4`). Two owner decisions of 2026-12-22
amend this ([ADR-0013](decisions/0013-component-version-resolution.md), amendment). `lock`
resolves a floating version of a GitLab-maintained component from the instance's public
bundle list (bead `gct-dzo`). And a resource that was GitLab-maintained and no
longer is can be locked at another version than GitLab uses, because no API shows its
bundles: an accepted, documented limit.

Slice 4 closed with four cases that stayed not checked as documented limits, not as later
work (owner decisions, 2026-12-22, with beads `gct-f1m.13`, `gct-f1m.2` and `gct-wfs`). Two
of them are compared since the slice 5 context file (bead `gct-0uw`):
`include-forms/rules-changes-compare-to-invalid` and `include-forms/rules-changes-compare-to`
(`rules.changes`). The limit was that the evaluation context held one ref and one SHA, so
the tool could not tell a `compare_to` ref that does not exist from one it does not know,
and had no diff against it. This page said that deciding them needed a set of refs in the
evaluation model, a data-model change and an ADR. The context file decides them with less:
`diffs` gives, for a ref as `compare_to` names it, the files changed since the merge base
with it, or `null` when the ref does not resolve; a ref it does not list is not known, and
the include is then left undecided (exit 2). That choice is an amendment to
[ADR-0009](decisions/0009-scope-config-processing-vs-pipeline-simulation.md), which the
owner accepted on 2026-12-22 (bead `gct-8ny`). One limit remains:

- `interp/limit-expansion-size-under` (`yaml.limits.parsed-size`). The parsed size is exactly
  at the limit, which GitLab accepts. The tool estimates that size and keeps a margin,
  because the true size can come out larger than the estimate; at the limit itself it cannot
  prove the verdict, so it does not give one. It joins the two slice 3 cases of the same
  limit.
The fourth case, `include-forms/remote-url-too-long`, is compared since bead `gct-q2z`.
GitLab's HTTP client refuses a URL of more than 15,000 characters before it connects, nothing
rescues the error, and pipeline creation answers its catch-all error with a correlation id
that differs on every run. The other URLs that client cannot parse (a space, a character
outside ASCII, a stray `%`) take the same route (bead `gct-k5b`,
`include-forms/remote-url-*`), as do `http:` and `https:` with no slash after them (bead
`gct-tzt`).
Observed on the tier-2 instance on 2026-12-22, by hand, for the 13 cases of this kind
recorded by `gct-k5b`: the CI Lint API answers HTTP 500 for each, a URL of exactly 15,000
characters is fetched, and the seven `remote-url-*` cases with a definite error get the
recorded message. The two cases `gct-tzt` added were compared the same way by its worker.

A `remote:` URL over `ssh` or `git` is refused three times, with waits of 1 and 2 seconds,
one include after the other, so GitLab's 30 second limit on fetching is passed by the tenth
such include, and it answers `Request timed out when fetching configuration files.`
(`INC028`, bead `gct-pj3`). The recorder does not wait: each wait moves the clock that the
limit reads, and the recordings `include-forms/remote-url-ssh-nine` and `-ten` are the same
as with real waits. A GitLab 19.7.0-ee answered the first include's error for nine such
includes after 27.2 seconds and the timeout for ten after 30.2, in an `include:` list and in
a `spec:include`. A nested list that fails stops GitLab, which then waits on no later
include (`remote-url-ssh-nested-first`). The tool counts these waits only,
for the default limit, or for the 90 seconds of the ops flag `ci_config_fetch_timeout_override`
(`--feature-flag`, off by default; `include-forms/remote-url-ssh-override-*`, bead `gct-q3fx`). An
instance may set another limit, of 0 to 60 seconds, with an environment variable that is no setting of
the profile, and a slow server can time GitLab out on any configuration.

The owner decided on 2026-12-22 (bead `gct-gs2`) that the tool reports a configuration
GitLab crashes on as a certain error, as it already did for a template name that fails
the path check (`INC022`). In `pipeline` mode the error is GitLab's catch-all message with the
id written as zeros, and the extended view names the Ruby error: `INC027` for these 16 URLs,
`YAML011` for those that join a non-ASCII `!!binary` string with other
non-ASCII text. In `lint` mode both stay not checked (exit 2), because the CI Lint API answers
HTTP 500. Observed on the tier-2 instance on 2026-12-22 for three binary joins (an unknown key,
a `parallel:matrix` value, a need) and two URLs (a space, no slash after `https:`): each is a
500 without `dry_run`, and the catch-all error with `dry_run=true`, which simulates pipeline
creation. One recorded crash stays not checked in `pipeline` mode too,
`keywords/binary-tags-before-inherit-conflict`: `default:` holds both such a join and an
image conflict, and the tool does not know which of the two GitLab raises first.

Bead `gct-vc4` looked at the four kinds of crash that were left not checked:

- A non-ASCII `!!binary` URL of a `remote:` include is `INC027` (`yaml/binary-include-remote-*`).
- In `include:rules:exists`, a non-ASCII `!!binary` path that names a variable with a non-ASCII
  value is `YAML011` (`yaml/binary-include-rules-exists-*`). Three neighbours stay not checked: the
  same in a `regexp`, a value that is not ASCII only through another variable, and the comparison
  of such a path with a non-ASCII file name.
- An array input whose message joins a non-ASCII `!!binary` item and other non-ASCII text is
  `YAML011` (`inputs/binary-array-*`, `keywords/binary-job-input-array-raises`).
  Bead `gct-05u` made the messages keep their encoding, so an array that holds such an item and
  causes no crash is checked too (`inputs/binary-array-valid`).
  GitLab parses an input value that is not a string input's as JSON, with Oj. Bead `gct-x2mq` decided
  a `!!binary` string of non-ASCII JSON, an array that holds a `!!binary` item beside `.nan` or a
  symbol, a form feed or a null byte around the JSON, and the same values in a job's `inputs:`. These
  stay not checked: a number Oj reads leniently, a comment or `NaN`, as in
  `inputs/binary-value-json-lenient-numbers`, a form feed inside the JSON, and JSON that is not valid
  UTF-8 (GitLab parses it to text with the invalid byte, and raises an `ArgumentError` when it builds
  the configuration, which the recorder does not record).
- A `release` on which GitLab crashes is `KEY018` (`keywords/release-*-raises*`, bead `gct-u6h`). A
  GitLab 19.7.0-ee instance does crash on these 18 configurations (2026-12-23, HTTP 500, and the
  catch-all error with `dry_run`). The tier-1 recorder accepts the `TypeError` and the
  `NoMethodError` Ruby raises there only from the files where GitLab raises them: anywhere else
  they may be gaps of its own.

Deviations from the scope table above: `check --format gitlab` was deferred to slice 2 with
keyword validation (delivered there), `where-used` was added to the commands, and include wildcards
(`File.fnmatch`) were delivered in slice 1.

## 4. Later slices

| Slice | Scope | Observation point | Main risk |
|---|---|---|---|
| **2. Entry framework and core keywords** | Validator catalogue; `:new`/`:composed` passes and gating; lowercased messages; job classification; `Root`, `Jobs`, `Job`, `Hidden`, `Bridge` (structure), `Default`, `inherit`, `Commands`, `Stage(s)`, `Image`, `Services`, `Variables`, `Cache`, `Artifacts`, `Rules` (structure), `Workflow` (structure), `When`, `AllowFailure`, `Needs` (structure), `Tags`, `Timeout` (ChronicDuration port), `Retry`, `Interruptible`, `Environment`, `Only`/`Except`; `default:` inheritance with shared-object semantics; implicit defaults; `trace` covers `default` and implicit values; the four logical checks of the core keywords (the chosen stage exists, `needs` targets exist in current or prior stages and are not duplicated, `on_stop` consistency, `needs` cycles), so `check` exits 0 on a configuration GitLab accepts | O2, plus `valid` and the first logical error | Exact reproduction of gating and duplicated errors |
| **3. Remaining keywords, normalize, logic** | Remaining entries (release, pages, id_tokens, hooks, secrets, coverage, dependencies, trigger, parallel, publish, manual_confirmation, run); JSON-schema-validated keys (needs a dependency ADR); `parallel` and `parallel:matrix` with the normaliser's errors; the logical checks of these keywords (`dependencies`, `trigger:include` jobs, `pages:publish`, `identity`, needs expanded by `parallel`); `Result#builds` parity | O3 | `json_schemer` message parity; EE keywords need the EE oracle |
| **4. Inputs, other include types, lockfile** | `interp` (header, inputs typing, functions, size limits); `include:inputs`, `spec:include`; `include:rules` (needs `expr` and `vars`); variables in locations; `template` (vendored bundle per version); `project`, `component`, `remote` through `source.Lock` and the `lock` command; `diff` | O1–O3 | Component version resolution (docs and code disagree); remote include caching |
| **5. Simulation** | `expr` complete, `vars` precedence and expansion, `rules`, `only`/`except`, `workflow:rules`, `needs` pruning; `simulate --context` | O4 | Oracle: pipeline creation does not run outside Rails today |
| **6. Production readiness** | Public Go API (decided: none for 1.0, [ADR-0016](decisions/0016-no-public-go-api-for-1-0.md)), release process, performance tuning, `--format codequality` (GitLab Code Quality report, so diagnostics show in merge requests) | – | – |

Slice 2 exit criteria (bead `gct-c1p`): every slice-2 fixture, the `logic.stages`,
`logic.needs`, `logic.environment` and `logic.dag` cases among them, passes at O2 or is a
listed known difference; tier-1 versus tier-2 calibration shows no unexplained difference;
`trace` covers `default` and implicit values; and `check` exits 0 on a configuration of
core keywords that GitLab accepts, 1 when GitLab rejects it, and 2 when something out of
scope was met. The four logical checks moved from slice 3 by an owner decision (bead
`gct-auo.6`); slice 3 keeps the logical checks of its own keywords.

Slice 6, server-side injections (stage 5b): `--injections FILE` applies content the user
recorded, with `policy-inject` derivations, and the tool says when none were given
([CLI reference](../reference/cli.md#recorded-injections)). **Not reproduced**: how GitLab EE
combines a required template or a pipeline execution policy with a project's configuration
(EE code, never recorded), scan execution policies' generated jobs, the reserved
`.pipeline-policy-pre`/`-post` stages (an injected job there is reported as not checked), and
policy variable precedence.

## 5. Rough effort

Revised on 2026-12-18, after slices 0 and 1.

The bead estimates are engineer-hours for one experienced Go engineer with oracle access.
They are kept as **relative sizes**. What slices 0 and 1 showed is how they convert:

| | Estimated | Observed |
|---|---|---|
| Slices 0 and 1 | 373 engineer-hours (41 beads) | about 7 hours of wall-clock, with 4 to 8 agents in worktrees, an independent review per slice and one usage-limit pause |

Coding was not the constraint. The elapsed time went to landing branches in order
(`docs/upstream-map.yaml` conflicts on most merges), to the full check after each landing,
and to the exit reviews and the fixes they asked for. Expect the same for the next slices:

| Slice | Bead estimate | Expected elapsed with an agent fleet | What bounds it |
|---|---|---|---|
| 2 | 212 h | 1 to 2 working days | the entry framework is one serial bead that the keyword beads wait on; tier-2 oracle access ([§6](#6-decisions-needed-before-slice-0)) is needed before the exit |
| 3 | 148 h | 1 day | one human decision: how schema-validated keys are checked |
| 4 | 222 h | 1 to 2 days | one human decision (component versions); fixtures for the remaining include forms need tier-3 access; wildcards are already built (slice 1) |
| 5 | 182 h | 1 to 2 days | a new oracle for pipeline creation has to be spiked first |

Confidence: medium for slice 2, low beyond. The observed ratio comes from composition work
with a recorded oracle; validation work has more message-level parity, which is where the
slice 1 reviews found the defects. Revise again at the slice 2 exit.

## 6. Decisions needed before slice 0

| Decision | Options | Recommendation |
|---|---|---|
| Repository licence | MIT, Apache-2.0 | Apache-2.0 (patent grant). Both are compatible with the vendored libyaml port (MIT) and with GitLab CE code outside `doc/` and `ee/` (MIT). The Go code translates GitLab's logic, so GitLab's MIT notice goes in `NOTICE` either way |
| Target GitLab version | latest stable (19.7.x), or `master` | Latest stable, so goldens match what self-managed users run; re-pin each minor release |
| Use of GitLab `doc/` (CC BY-SA 4.0) and `ee/` (EE licence) content in fixtures | include, exclude | Exclude from the repository; derive EE behaviour from black-box oracle output ([testing.md §3](testing.md#3-where-cases-come-from)) |
| YAML syntax error wording | emulate libyaml text exactly, compare by category | Exact text, since the clean differential fuzz run of slice 6; category and position before |
| Tier-2 and tier-3 oracle access | Docker Hub (or a mirror) for GitLab EE images; a gitlab.com token and scratch project | Needed by slice 2 for calibration, not for slice 1 |

## 7. How the plan is tracked

The plan is held as beads, not as checklists in this page. Each slice is an epic
(label `slice:N`), and each row of the work breakdown is a bead under it, with its
acceptance criteria, an estimate and a link to the section it implements.

- A slice ends with a milestone bead, `Slice N exit`, that carries the slice's exit
  criteria. It blocks the next slice's epic, so `bd ready` shows only work of the
  current slice.
- Decisions that need a person carry the label `human`: `bd human list`.
- Each bead names the model and reasoning effort it is meant for, as metadata and as
  labels (`model:opus`, `effort:high`, `role:implement`). Epics are orchestration and
  exit milestones are review: both run on the strongest model. Everything else is
  capped one tier below, and mechanical work goes lower still.
- Fields have one job each: the description says what and why, design holds the
  approach and risks, acceptance holds the checkable criteria, notes hold execution
  guidance, and `spec_id` links the section the bead implements.
- `bd epic status` shows progress per slice; `bd swarm validate <epic>` shows the
  waves of work that can run in parallel.

The commands are in [Plan and track work](../how-to/track-work.md).
