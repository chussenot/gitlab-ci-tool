# Proposal: add the compatibility harness

## Why

The project promises one thing: for every feature listed as implemented, the tool gives
the same result as the pinned GitLab (19.7.0-ee, `gitlab-pin.yaml`). That promise is only
checkable once GitLab's own results can be recorded and replayed offline. Slice 0 builds
that harness before any engine code, so every later slice is measured from its first
commit ([implementation-plan.md §2](../../../../docs/explanation/implementation-plan.md#2-slice-0-harness-first),
[ADR-0008](../../../../docs/explanation/decisions/0008-oracle-strategy.md)).

The fixture format and the oracle's JSON are a contract shared by the oracle, the recorder,
the runner, the matrix generator and every fixture written in later slices. They are fixed
here, field by field, against [fixture-format.md](../../../../docs/reference/fixture-format.md),
before any of those programs is written.

## What Changes

- A compatibility case is one txtar archive under `testdata/compat/<area>/<name>.txtar`
  with a header (`area:`, `features:`, `source:`), a `case.yaml`, the case's repository
  files and recorder-written `expected/` results.
- The tier-1 oracle (`tools/oracle`) runs GitLab's own Ruby at the pinned commit on a case
  and prints one JSON object: `stamp`, `valid`, `errors`, `warnings`, `yaml_error`,
  `merged`, `merged_yaml`, `stages`, `jobs`, `includes`, with tagged values for what JSON
  cannot carry. It serves `include:local` from the case's own files.
- The recorder (`tools/oracle record`) is the only writer of `expected/`; recording is
  idempotent.
- An offline Go runner replays every case against the engine (a stub in this slice) and
  compares the tool's GitLab view with the recording, field by field, under fixed policies
  (`exact`, `category`), counting fields of stages not yet implemented as not implemented.
- `testdata/compat/known-differences.yaml` lists accepted mismatches; it is strict in both
  directions.
- `tools/compatgen` regenerates the matrix section of
  [gitlab-compatibility.md](../../../../docs/reference/gitlab-compatibility.md) from runner
  results; the section cannot be edited by hand.

## Capabilities

### New Capabilities

- `compat-fixtures`: the txtar case format: header lines, `case.yaml`, repository files,
  the `expected/` naming rule.
- `oracle-protocol`: the tier-1 oracle's invocation and its JSON result, including the
  stamp and the tagged-value encoding.
- `compat-comparison`: the offline runner: comparison policy per field, not-implemented
  fields, the strict known-differences list, per-case results.
- `fixture-recorder`: recording a case or a directory of cases, idempotence, the only
  writer of `expected/`.
- `compat-matrix`: generation of the compatibility matrix from per-case results and the
  status rules.

### Modified Capabilities

None: `openspec/specs/` is empty.

## Impact

- New: `tools/oracle/` (Ruby, run in a container image pinning Ruby 3.4.13 and the GitLab
  commit), `tools/compatgen/`, a Go test helper for the runner, `testdata/compat/`,
  `testdata/compat/known-differences.yaml`, `mise` tasks for recording and regeneration.
- Changed: the generated section of `docs/reference/gitlab-compatibility.md`; new how-tos
  for building the oracle image and recording a case.
- Go CI on pull requests stays free of Ruby, Docker, network access and credentials: it only
  replays recordings.
- No new dependency of the Go module: `go.mod` has none today, and `golang.org/x/tools/txtar`
  would need an ADR. The txtar format is small enough to read with an in-repository reader
  (design.md, D2).
