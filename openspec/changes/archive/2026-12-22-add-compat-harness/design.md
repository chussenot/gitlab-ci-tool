# Design: the compatibility harness

## Context

See proposal.md for the motivation. The binding inputs are:

- [docs/reference/fixture-format.md](../../../../docs/reference/fixture-format.md): the contract.
  Every spec of this change agrees with it field by field; where another page disagrees,
  fixture-format.md wins and the disagreement is listed under Open Questions.
- `gitlab-pin.yaml`: version `19.7.0`, tag `v19.7.0-ee`, commit `e550935b1397…`, edition
  `ee`, Ruby `3.4.13`. Read by the oracle image, the recorder and the runner; it is the only
  place the pin lives.
- [ADR-0008](../../../../docs/explanation/decisions/0008-oracle-strategy.md) (three oracle
  tiers; tier 1 is the only one built here), [testing.md §2](../../../../docs/explanation/testing.md#2-compatibility-fixtures),
  the Phase 0 spike in `tools/oracle-spike/` (about 70 hand-written stubs, Ruby 3.3).
- The four Phase 0 decisions taken: Apache-2.0; latest stable GitLab; no GitLab `doc/` or
  `ee/` content in fixtures; YAML syntax errors compared by category and position.

## Goals / Non-Goals

**Goals:**

- Record GitLab's result for a case once, replay it forever without Ruby.
- Make every comparison rule explicit and per field, so a pass means the same thing in
  every slice.
- Make an accepted difference visible and short-lived (strict list).

**Non-Goals:**

- Tier-2 (Docker) and tier-3 (gitlab.com) oracles, differential fuzzing, scheduled
  re-recording and drift detection: later slices.
- Spec mining (recording GitLab's own specs as cases): slice 1 (`gct-c9s`) uses this format.
- Any engine stage: the runner drives a stub that implements no stage.

## Decisions

### D1. One JSON document per `run`, not a long-lived JSONL loop

ADR-0008 describes a long-lived JSONL request/response loop. Slice 0 needs ten cases and
the recorder runs outside pull-request CI, so `tools/oracle run <case>` boots once per case
(the spike measured 0.7 s including boot). `record` may batch several cases in one process,
but its output is still one result per case. A JSONL server is an optimisation for
differential fuzzing and can be added without changing the result format.

### D2. An in-repository txtar reader

`go.mod` has no dependency, and adding `golang.org/x/tools` needs an ADR. The txtar format
is a comment and `-- name --` markers; a reader and writer of about 60 lines that work on bytes avoid the dependency; file
access stays in `_test.go` files and tools, so the I/O-boundary test (gct-mvz) holds.
The Ruby side has its own reader in `tools/oracle`. Alternative rejected: the x/tools
package, for a format this small.

### D3. The feature catalogue is a data file

The matrix is generated, so its rows cannot come from the page they are written into.
`tools/compatgen/features.txt` holds, per feature: id, group (the matrix's `###`
headings), description, planned slice. It is seeded from today's hand-written matrix. The
case loader validates `features:` against it, and `tools/compatgen` renders it with
statuses. Alternative rejected: parsing the ids out of the generated section itself, which
makes the generator read its own output.

### D4. The tool's side of the comparison is a GitLab-view projection

The runner does not compare diagnostics objects. It asks the engine for a value with the
oracle's shape (`valid`, `errors`, `warnings`, `merged`, `stages`, `jobs`, `includes`),
built from the GitLab view only (`reported_by_gitlab` diagnostics, ADR-0006), plus the set of
stages the engine implements. The stub returns "no stage implemented", which is why every
case counts as not implemented in slice 0.

### D5. `category` for YAML syntax errors compares the line only

fixture-format.md says "same `line`". The column is recorded (`yaml_error.column`) but not
compared, because libyaml reports the context mark's column and the vendored port is not
yet proven identical there (ADR-0004). Tightening to line and column, then to exact text,
is a later change to the policy table, gated on a clean differential fuzz run.

### D6. `merged_yaml` and `stamp` are recorded, not compared

`merged` is the parsed form of `merged_yaml`, so comparing both would double-report one
difference, and the YAML emitter's formatting is not a compatibility claim. `merged_yaml`
is kept for humans and for a future `check --format gitlab` golden.

### D7. Result file name carries the tag form

The pin's tag is `v19.7.0-ee`, so the file is `expected/gitlab-src@v19.7.0-ee.json`, as
fixture-format.md and testing.md show. implementation-plan.md writes
`gitlab-src@<version>-<edition>` without the `v`; fixture-format.md wins.

### D8. Recorder canonical JSON

Two-space indentation, protocol field order at the top level, GitLab's order inside
`merged`, a trailing newline. Equality for idempotence is computed on the parsed value with
`stamp.recorded_at` removed, so formatting changes in the recorder do not churn
`recorded_at`.

### D9. The oracle's one seam inside CI config code

Plan risk 1 names `External::File::Local#fetch_local_content` as the first choice for the
in-memory repository. That method only fetches bytes; every check and message around it
stays GitLab's. The oracle-protocol spec allows exactly this seam and requires listing it.
If GitLab's Gitaly batching makes it unworkable, the fallback is a fake
`project.repository` object (infrastructure), not a patch to include logic.

## Risks / Trade-offs

- [Ruby 3.4.13 changes Psych or `inspect` output seen on 3.3] → `gct-wjh` runs the spike on
  3.4.13 before any recording; its findings go into yaml-and-interpolation.md §6.
- [The local-file seam drifts on a re-pin] → it is listed in the oracle's stub list, which
  `tools/upstream` (gct-0jg) watches.
- [`category` hides a real wording bug] → known; ADR-0004 tracks tightening it.
- [Feature ids in later slices need sub-ids (`extends.multi-level`)] → adding a row to the
  catalogue is a one-line change, reviewed like any other.

## Migration Plan

Nothing to migrate: no fixtures exist yet. The hand-written matrix becomes the seed of
`tools/compatgen/features.txt`, then the section between the markers becomes generated.

## Open Questions

None that change the specs; the contradictions found in the documentation are reported to
the orchestrator and resolved in favour of fixture-format.md here.
