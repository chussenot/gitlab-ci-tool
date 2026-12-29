---
title: "Testing strategy"
description: "Differential testing against GitLab's own code, recorded fixtures, invariants and what CI runs."
audience: contributors
---

# Testing strategy

> Status: **partly implemented (slice 3)**. Implemented: the unit, stage golden, CLI golden,
> compatibility (offline replay, generated matrix), provenance invariant, fuzz (`yamlx`),
> differential fuzz (`tools/difffuzz`)
> corpus and benchmark (`internal/bench`) layers. Planned: the
> scheduled re-record layers, and the rest of the design below. Defines how compatibility is demonstrated. Oracle choice is
> recorded in [ADR-0008](decisions/0008-oracle-strategy.md); the research behind it is in
> [research/oracles-and-prior-art.md](research/oracles-and-prior-art.md).

The project makes one kind of promise: *for the features listed as implemented in
[gitlab-compatibility.md](../reference/gitlab-compatibility.md), the tool produces the same result as
GitLab X.Y*. Every test layer below exists to make that promise checkable, or to protect
the provenance model that GitLab does not have.

## 1. Layers

| Layer | What it proves | Where | Runs |
|---|---|---|---|
| Unit | Each algorithm is correct in isolation (merge, wildcard translation, expression lexer, duration parser, scalar resolution) | `*_test.go` next to the code | every PR |
| Stage golden | Each stage's output tree (with provenance) for small inputs | `internal/<stage>/testdata/*.txtar` | every PR |
| **Compatibility** | Our "GitLab view" equals recorded GitLab results | `testdata/compat/**/*.txtar` | every PR (offline replay) |
| Provenance invariants | Every final value has a complete, well-formed derivation | property tests over compat and generated cases | every PR |
| Invariants over the whole corpus | Every case, replayed with its context, lockfile, variables, flags and (`dry_run`) simulation, breaks only the listed invariants | `TestCompatCases` and `knownViolations` in `internal/invariants` | every PR |
| CLI golden | Human and JSON output of each command, exit codes | `internal/cli/testdata/*.txtar` | every PR |
| Corpus | Real-world configurations: the tool does not crash, answers the same twice and as recorded | `testdata/corpus/sources.json`, `tools/corpus` | nightly |
| Fuzz | No panics, no non-determinism; parser robustness | Go native fuzzing | nightly, plus seed corpus on PR |
| Differential fuzz | No unknown divergence from the tier-1 oracle on mutated inputs | [`tools/difffuzz`](#25-differential-fuzzing) (needs the oracle) | nightly |
| Re-record | Goldens still match the pinned GitLab; upstream drift detection | scheduled pipeline (needs oracle container) | weekly + on re-pin |
| Benchmarks | The tool stays within its budgets, and provenance cheap, on large configurations (§ 7) | `internal/bench` | nightly, tracked |

Go CI on pull requests never needs Ruby, Docker, network access or credentials.

## 2. Compatibility fixtures

### 2.1 Format

One case is one [txtar](https://pkg.go.dev/golang.org/x/tools/txtar) archive: readable
in review, multi-file, diff-friendly.

```
Extends chain overrides image but keeps tags from the base.
area: extends
features: [extends.multi-level, merge.deep-hash, merge.array-replace]
source: hand-written            # or spec-mined:spec/lib/gitlab/ci/yaml_processor_spec.rb:1234, corpus:templates/...
-- case.yaml --
entry: .gitlab-ci.yml
mode: lint                       # lint (raw content) | pipeline (synthetic include wrapper)
settings: {}                     # overrides of application settings (defaults: pinned GitLab)
feature_flags: {}                # overrides (defaults: pinned GitLab default_enabled)
variables: {}                    # CI/CD variables visible to include expansion / rules
-- .gitlab-ci.yml --
include: templates/language.yml
build:
  extends: .go-template
  image: golang:1.25
-- templates/language.yml --
include: templates/base.yml
.go-template:
  extends: .base-template
-- templates/base.yml --
.base-template:
  image: alpine
  tags: [docker]
  script: [make]
-- expected/gitlab-src@v19.7.0-ee.json --
{ "stamp": {...}, "valid": true, "errors": [], "warnings": [], "merged": {...},
  "stages": [...], "jobs": [...], "includes": [...] }
```

- Files under `expected/` are **written only by the recorder**, never by hand. The header
  line `source:` records where the input came from (licence tracking, see §6).
- `mode` matters: GitLab's pipeline creation wraps the root file in a synthetic
  `include: [{local: .gitlab-ci.yml}]`, while CI Lint passes raw content. Error prefixes
  and include counting differ ([research/includes.md](research/includes.md) §9). The
  third mode, `dry_run`, asks which jobs a pipeline would have (O4): its `context.json`, a
  `--context` file, says which pipeline ([fixture format](../reference/fixture-format.md)).
- The `stamp` records oracle id, GitLab version, commit, edition, Ruby / Psych / libyaml
  versions, every feature flag and setting value used, and the recording date.

### 2.2 What is compared

| Field | Policy | Notes |
|---|---|---|
| `valid` | exact | |
| `errors` | exact, ordered | GitLab stops at the first fatal error at most stages; only diagnostics with `reported_by_gitlab = true` are compared ([ADR-0006](decisions/0006-dual-diagnostics-model.md)). |
| YAML syntax errors | exact | One error, a YAML syntax error, at the recorded line and column, with the recorded text. Until a differential fuzz run showed that the vendored scanner matches libyaml ([ADR-0004](decisions/0004-yaml-parsing-layer.md)) the text was not compared. |
| `warnings` | exact, ordered | capped at 25 by GitLab |
| `merged` | exact, **order-sensitive** | Parsed `merged_yaml`. Key order is observable in GitLab and is compared. |
| `stages` | exact | |
| `jobs` | exact per job, order-sensitive | `YamlProcessor::Result#builds`: tier-1 only, richer than the Lint API. |
| `includes` | exact | GitLab's include metadata projection (type, location, blob, raw, extra, context_project, context_sha). |
| `pipeline` | exact, ordered | Mode `dry_run` only: the outcome, GitLab's messages, the created jobs with stage, `when`, `allow_failure`, `failure_reason`, `needs` and `start_in`. |

### 2.3 Known differences

A mismatch fails the build unless the case is listed in
`testdata/compat/known-differences.yaml` with an id, a reason, and a link to the row in
[gitlab-compatibility.md](../reference/gitlab-compatibility.md). The list is **strict**: a listed
case that starts passing also fails, so the list cannot rot.

### 2.4 The compatibility matrix is generated, not asserted

Each case declares `features:` ids. A generator aggregates results per feature id and
rewrites the generated section of [gitlab-compatibility.md](../reference/gitlab-compatibility.md):

- **Implemented**: every case for the feature passes, the feature has at least one valid
  and one invalid case, and there are no known differences.
- **Composition matches, validation pending** is the state of a feature whose cases all match on every
  field the tool computes while the recordings hold fields it does not compare yet.
- **Not implemented**: no case matches on the fields computed. A single case reports *not implemented* when it matches on every field the tool
  computes but the recording holds a field the tool does not compare. A case passes only when
  every recorded field is compared and equal ([fixture format](../reference/fixture-format.md#comparison)).
  A valid configuration records `valid`, `stages`, `jobs` and the rest. Since slice 3 the tool
  computes all of them, `stages` and `jobs` (GitLab's `Result#builds`, O3) included; a case it
  does not claim in full names its reason (`blocked_by`).
- **Partial**: some cases pass, or known differences exist (listed). A feature that `features.txt`
  marks `never complete` holds something no recording can show: it is Partial whatever its cases say.
- **Unsupported**: no implementation. The tool emits an explicit diagnostic when it meets
  the feature (it does not silently approximate).

A pull request cannot mark a feature implemented by editing prose.

### 2.5 Differential fuzzing

`tools/difffuzz` asks the tool and the tier-1 oracle the same question about inputs nobody
wrote: a committed case with one file changed by one to three mutations of its YAML syntax or
its bytes. It compares as the replay does, with two outcomes that are no divergence: what the
tool says it does not check, counted by reason, and an input the oracle refuses (invalid UTF-8,
mostly), grouped by reason and by the place that raised. A group that is a crash of GitLab's own
code fails the run like a divergence, unless `known.txt` lists it. Every other difference is a divergence, minimised and written as a
case; one that `tools/difffuzz/known.txt` does not list, with a reason, fails the run.

It is a driver, not a `go test -fuzz` target: the oracle needs seconds to load GitLab's code and
milliseconds per case, so inputs are recorded a thousand at a time. Input *n* of a seed number is
always the same bytes. The nightly workflow uses its run number as the seed; it uploads what it
finds and changes nothing: turning a finding into a case is done
[by hand](../how-to/record-compatibility-fixtures.md#fuzz-the-tool-against-the-oracle).

Its limits: it compares under the default Ruby only; it mutates syntax and does not know the
keywords; and where GitLab's own code raises an exception the recorder does not accept, nothing is
compared: the run only says whether the tool gave an answer there.

## 3. Where cases come from

| Source | Volume | How | Licence |
|---|---|---|---|
| Hand-written edge cases | grows per feature | written with the feature, recorded with tier 1 | ours |
| **Spec-mined** | ~2.5k examples in `spec/lib/gitlab/ci/config/**`, `spec/lib/gitlab/config/**`, `yaml_processor_spec.rb` | Run GitLab's specs under the tier-1 bootstrap with a recorder prepended to `YamlProcessor#execute`, `Config#initialize`, `Extendable#to_hash`, `Tags::Resolver#to_hash`; each captured input becomes a case. Static extraction is impractical (nested `let`s). | MIT |
| GitLab templates | 134 files | Wrapped in a host config the way `spec/lib/gitlab/ci/templates/templates_spec.rb` does | MIT |
| GitLab's own CI configuration | `.gitlab-ci.yml` + 82 files in `.gitlab/ci/` + 52 nested | Real-world, heavy use of `include:local`, `rules`, `!reference`, `needs`, matrices | MIT (outside `ee/`) |
| Public template ecosystems | to-be-continuous, Salsa CI, freedesktop ci-templates, `gitlab.com/components/*` | [Pinned references](#31-the-real-world-corpus), per-source licence recorded | varies |
| Fuzz-found divergences | open-ended | Minimised by the differential fuzzer, then committed | ours |
| GitLab docs examples | ~550 YAML blocks | **Not used.** GitLab's `doc/` content is excluded, as its `ee/` text is (decision `gct-czm`) | CC BY-SA 4.0 |

Rule: **every discovered incompatibility becomes a compat case** before it is fixed.

### 3.1 The real-world corpus

The repository stores **nothing third-party** for it: no snapshot of another project's
configuration, only references and licence names.
[`testdata/corpus/sources.json`](../../testdata/corpus/sources.json) gives, per source
(GitLab's own configuration, two to-be-continuous templates, Salsa CI, freedesktop
ci-templates, three `gitlab.com/components`), the git URL, a full commit, the SPDX licence
as that repository states it, and the entry files. Of GitLab, only `.gitlab-ci.yml`,
`.gitlab/` and `LICENSE` are checked out, so no file of its `ee/` or `doc/` is fetched.

`mise run corpus` (`tools/corpus`) fetches each commit shallow into a cache outside the
repository (trying again when the host refuses), verifies it, and runs `check` twice on every entry file. It fails when a run
crashes or reports an internal error (a panic, `TOOL002`, exit 3), when the two runs differ
in exit code or output, when a fetch fails, or when a file's answer is not the one the
manifest records. It does **not** require a file to be valid: there is no oracle for these
files. Each is checked alone, with no context, no lockfile and
not against GitLab, so a template that needs inputs or a sibling job is invalid, and an
unlocked external include is "not checked". The summary table counts each verdict.

Each entry records the expected `verdict` (`valid`, `invalid` or `not-checked`) and, for an
invalid file, the `code` of its first error diagnostic, not its text. A run that differs
prints the file, what was expected and what it got, so "valid stays valid" holds across
versions of the tool. `mise run corpus -- -update` rewrites the manifest from a run (not one
with a crash or a failed fetch). A change of verdict is reviewed like a golden file: the
commit that changes the manifest explains the diff. A recorded verdict is what the tool
answered, not proof that GitLab would answer the same.

The nightly [`corpus.yml`](../../.github/workflows/corpus.yml) also runs `BenchmarkMonorepo`
on the fetched GitLab configuration and keeps the figure; it has no budget. It does not run
on pull requests, which would then depend on third-party hosts. To move a pin, edit its
commit (`git ls-remote URL HEAD`), run with `-update`, and check that the source's licence did not change.

## 4. Provenance testing

GitLab has no provenance, so no oracle exists for it. Correctness is checked by invariants
and goldens instead.

1. **Erasure equivalence**: stripping provenance from our output equals the GitLab view.
   Provenance must never change values.
2. **Completeness**: every leaf of the final tree has a derivation DAG whose every path ends
   in a `parse` (with a valid position in a known document), `inject` or `policy-inject`
   derivation. No dangling or empty derivations.
3. **Soundness of positions**: for every `parse` leaf, re-reading the source document at
   the recorded span yields the lexeme recorded in the derivation.
4. **Override correctness**: for every `override` derivation, the shadowed value is not
   equal in position to the winner, and removing the winner's document (when it is an
   include) makes the shadowed value win. This is checked by re-running the engine with the
   include removed, on a sample.
5. **Trace goldens**: `trace` output for curated cases (the brief's three-file example
   among them) is golden-tested in human and JSON form.

`internal/invariants` runs 1–4 on every snapshot of every compatibility case and of
generated multi-file configurations (`invariants.Generate`: includes, `extends` chains,
`!reference`, anchors, merge keys, duplicate and typed keys), together with stage legality
of every derivation, stage monotonicity (a value a stage did not touch keeps the very same
derivation), reference routes (a resolved `!reference` reaches the tag's own derivation, so
the `extends` or `<<` that carried it is kept) and the diagnostics' marking rules. A position is "the same" when the origins
are: the sites of the operations on the way (an `extends` name, a `<<` key) are not where a
value was written. A test per invariant breaks it on purpose and checks that it is caught.

No invariant is weakened or skipped as a whole. A defect the whole-corpus run finds and
that is not fixed yet is one entry of `knownViolations` (`internal/invariants/known_test.go`):
a case (or every case), the text of the violation and its bead. The list may only shrink: an
entry that no longer occurs fails the test. The removal check (4) and the determinism and
erasure tests run on fewer cases: those without variables or feature flags, without their
context or lockfile. Two merge rules follow from
the invariants:

- a key present on both sides of a merge takes the winning side's key node, so a job's own
  key reports where the job wrote it, not the position of the same key in a base;
- one written value that reaches a key by two routes (a merge key or an alias, and
  `extends` or an include) records no override: nothing was shadowed. Both routes are kept
  under a join, so `explain` and `where-used` still show each.

## 5. Determinism

- Run each compat case twice in one process and once with `GOMAXPROCS=1`; outputs must be
  byte-identical. `internal/invariants` also runs every case and generated input
  concurrently with a raised `GOMAXPROCS`, each run on a fresh in-memory file system, and
  compares every rendered snapshot, the merged YAML and JSON, the provenance JSON, the
  include metadata and the diagnostics with their marks.
- `FuzzEngine` (`internal/invariants`) feeds an entry file and one included file to the
  engine: it must never panic, every node must keep a valid derivation, and two runs must
  give the same bytes. `FUZZ_ALL_INVARIANTS=1` checks every invariant, to explore.
- No Go map iteration reaches output: enforced with a lint rule (forbid `range` over maps in
  `internal/render`) and by the byte-identity test.
- No wall-clock, environment or network data in output unless the user asks for it
  (lockfile timestamps are the only exception and are excluded from comparisons).

## 6. Drift and re-recording

`tools/oracle/drift` (`mise run drift -- <step> --ref <tag>`) reports what a candidate GitLab
release tag would change against the pin, without changing the repository.
`.github/workflows/oracle-drift.yml` runs it weekly against the highest `vX.Y.Z-ee` tag, and on
demand for a given tag. It writes the summary to the job summary and uploads the results; it
opens no pull request. A difference does not fail the run. How to read the results:
[Move the GitLab pin](../how-to/move-the-gitlab-pin.md).

1. **Re-record** (`record`): build the tier-1 oracle at the candidate and record the cases, in a
   copy, under the oracle id of the candidate tag.
2. **Diff per feature area** (`cases`): compare each case's recorded answers at the two ids.
3. **Upstream source watch** (`upstream`): the files of `docs/upstream-map.yaml` that differ or
   are gone, and new files of the CI configuration code and templates. A change to a mapped
   file matters even if no recording changed, because that points to a coverage gap.
4. **Feature-flag watch** (`flags`): flags the configuration code starts or stops consulting,
   and `default_enabled` flips or removals in `config/feature_flags`. EE flags show in step 2,
   in the flag values each recording lists.
5. **Message catalogue** (`messages`): the string literals added, removed or reworded in the
   mapped Ruby files and the new ones.
6. **Calibrate tier 1 against tier 2** (Docker) on the full corpus; any difference is a harness
   bug and blocks re-pinning. The drift job does not repeat it:
   `.github/workflows/oracle-tier2.yml` compares weekly at the pin, and runs on the pull request
   that changes the image digest. `tools/oracle/tier2 compare` sends the `lint` and `pipeline`
   cases to the CI Lint API, and `tools/oracle/tier2 calibrate` asks GitLab's pipeline creation
   service which jobs each `dry_run` case has
   ([Calibrate against a real GitLab](../how-to/record-compatibility-fixtures.md#calibrate-against-a-real-gitlab-tier-2)).

## 7. Performance

Benchmarks on: the GitLab monorepo CI configuration (many local includes), the largest
templates (Auto-DevOps), a synthetic 1,000-job configuration with 3-level `extends`, and a
200-instance `parallel:matrix`. The design target is that full provenance costs under 2× the time of a provenance-free run of the same
engine (measured with a build tag that stubs derivations, used only for this benchmark).

### 7.1 Budgets

`mise run bench-budgets` runs each workload below and fails when one passes a budget.
[`bench.yml`](https://github.com/chussenot/gitlab-ci-tool/blob/main/.github/workflows/bench.yml)
runs it every night and keeps the numbers; `mise run check` does not, as the load of the
machine would decide. One operation is `engine.Run` with every stage, up to `Result#builds`.

| Workload | Baseline time | Time budget | Baseline allocations | Allocation budget |
|---|---:|---:|---:|---:|
| `auto-devops` | 40 ms | 120 ms | 240150 | 300187 |
| `synthetic-1000` | 186 ms | 558 ms | 1680860 | 2101075 |
| `matrix-200` | 5.4 ms | 16.2 ms | 48545 | 60681 |

- **Workloads.** `auto-devops` includes the bundled `Auto-DevOps.gitlab-ci.yml` (64 jobs);
  `synthetic-1000` is described in § 7.2; `matrix-200` is one job with a 10 × 20
  `parallel:matrix`, GitLab's limit, and a job that needs it.
- **Baseline.** The minimum of 15 runs of about one second each, on a 4-vCPU Xeon 2.1 GHz container
  (Go 1.27.5), recorded 2026-12-23: the minimum, because load only ever adds time, and other
  processes ran during the last eleven. The runs are in `internal/bench/baseline-budgets.txt`.
- **Rule.** Time: 3 × the baseline, room for a slower or a loaded runner, so it catches a
  change of order and not a slow drift. Allocations: 1.25 × the baseline; they vary by less
  than 0.1 % between runs, so this is the budget that catches a regression. The nightly run
  compares the fastest of five.
- **Changing one.** The values are in `workloads` in `internal/bench/bench_test.go`; a test of
  `mise run test` fails when this table differs. Raise a budget only with a new baseline.

GitLab's own configuration has a benchmark and no budget. It is not in this repository:
`GITLAB_MONOREPO_DIR=DIR go test -run '^$' -bench Monorepo -benchmem ./internal/bench` reads it
from a checkout with `.gitlab-ci.yml` and `.gitlab/ci/`, and skips when the variable is unset.
At commit `24e7b595` of GitLab (the [corpus](#31-the-real-world-corpus) pin, 61 documents),
the median of five runs on a 4-vCPU Xeon 2.1 GHz container was 564 ms, 274 MB and 3.50 M
allocations per run; the nightly `corpus` job prints it again.

To see where the time of one configuration goes, use
[`--debug-stages`](../reference/cli.md#flags).

**Provenance.** `mise run bench-overhead` compares a run with derivations and one with the
stub of § 7.2. Medians of the first four of the 15 runs, alternating, on a quiet machine:

| Workload | with derivations | stub | time ratio | allocations, with / stub | allocation ratio |
|---|---:|---:|---:|---:|---:|
| `auto-devops` | 41.7 ms | 45.2 ms | 0.92 | 240,154 / 202,384 | 1.19 |
| `synthetic-1000` | 211 ms | 209 ms | 1.01 | 1,680,864 / 1,377,903 | 1.22 |
| `matrix-200` | 6.3 ms | 5.7 ms | 1.12 | 48,547 / 34,657 | 1.40 |

All are inside the 2× target. Four runs leave noise of 10 % or more in a time ratio (one is
below 1), so the time says "small", not how small; the allocation ratios are exact. The stub
is a lower bound (§ 7.2). The nightly run records the ratio; no gate fails on it.

### 7.2 Baseline (slice 1)

These numbers are the history of slice 1, whose engine stopped at stage 5; the `Jobs/SAST`
benchmark has since given way to Auto-DevOps. The benchmarks are in [`internal/bench`](https://github.com/chussenot/gitlab-ci-tool/tree/main/internal/bench);
`mise run bench` runs them (five runs each, for `benchstat`) and
`mise run bench-overhead` the with/without-derivations pair. The raw numbers are
committed in `internal/bench/baseline.txt`; the table is the median of five runs on a 4-vCPU
Xeon 2.1 GHz container (Go 1.27.5). The slice-1 engine covers stages 1–5, so these are the
costs of loading, includes, `extends`, `!reference` and the edge stages, plus rendering.

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `engine.Run`, small config (3 jobs, 1 include) | 220 µs | 228 KiB | 1,571 |
| `engine.Run`, `Jobs/SAST` template (21 KB, the largest that loads) | 2.77 ms | 1.44 MiB | 19,943 |
| `engine.Run`, synthetic 500 jobs | 34.0 ms | 19.6 MiB | 263,834 |
| `engine.Run`, synthetic 1,000 jobs | 63.1 ms | 37.1 MiB | 518,862 |
| `engine.Run`, synthetic 2,000 jobs | 123.9 ms | 72.2 MiB | 1,037,837 |
| stage `yamlx.LoadFile`, 2,000 jobs (21 files) | 55.7 ms | 31.3 MiB | 526,208 |
| stage `include` (loads every file), 2,000 jobs | 57.6 ms | 34.0 MiB | 526,956 |
| stage `extends`, 2,000 jobs | 27.9 ms | 26.5 MiB | 368,422 |
| stage `reference`, 2,000 jobs | 15.1 ms | 8.3 MiB | 134,084 |
| stage `render.MergedYAML`, 2,000 jobs | 36.0 ms | 15.8 MiB | 144,782 |

The synthetic configuration has 20 local include files, ten hidden `.mid-k` jobs extending
one `.base` (so every job is a three-level chain), and a `!reference` in every fourth job.
`Jobs/Dependency-Scanning.v2` is larger (29 KB) but starts with a `spec:` header, which the
engine did not implement then, so `Jobs/SAST` stood for "the largest template". Per-stage
numbers for 500 and 1,000 jobs are in the baseline file.

**Scaling.** Time and allocations grow linearly with the job count: 34 → 63 → 124 ms for
500 → 1,000 → 2,000 jobs (×1.9, ×2.0), allocations ×1.97 and ×2.00, and every stage
scales the same way. No quadratic behaviour was found. Loading the YAML is the largest
single cost (about 45 % of a run); about 62 µs and 520 allocations per job in total.

**Provenance overhead.** `-tags provstub` replaces `prov.New` with a function returning one
shared derivation (`internal/prov/new_stub.go`; the build is wrong on purpose). Medians of five runs:

| Benchmark | with derivations | stub | ratio | allocs with / stub |
|---|---:|---:|---:|---:|
| `Jobs/SAST` template | 2.77 ms | 2.76 ms | 1.00 | 19,943 / 14,523 |
| synthetic 500 jobs | 34.0 ms | 31.5 ms | 1.08 | 263,834 / 180,048 |
| synthetic 1,000 jobs | 63.1 ms | 54.7 ms | 1.16 | 518,862 / 352,957 |
| synthetic 2,000 jobs | 123.9 ms | 108.9 ms | 1.14 | 1,037,837 / 707,690 |

Derivations cost about 14 % time and 33 % allocations on the large inputs, well inside the 2×
target. The stub removes the derivation objects
only, not the spans and metadata nodes keep, so it is a lower bound of the cost of
provenance; the small configuration (0.2 ms) is too short to measure a difference above the noise.

