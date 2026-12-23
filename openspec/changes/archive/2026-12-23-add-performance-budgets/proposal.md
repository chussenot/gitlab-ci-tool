# Proposal: performance budgets and `--debug-stages`

## Why

The benchmarks of slice 1 have a baseline and no budget, so a change can make the tool several
times slower and pass every gate. A user whose configuration is slow cannot say which stage
takes the time ([testing.md §7](../../../docs/explanation/testing.md#7-performance),
[architecture.md §8](../../../docs/explanation/architecture.md)).

## What Changes

- **`--debug-stages`** on every configuration command: one line per stage that ran, with its
  wall time and the node count of its tree, on standard error. Standard output does not change.
- **Workloads**: Auto-DevOps, a synthetic 1,000-job configuration, a `parallel:matrix` of 200
  jobs, and GitLab's own configuration, read from a checkout the user names (not in this
  repository, skipped without it).
- **Budgets** for the first three, on time and on allocations, in testing.md §7, derived from a
  measured baseline; a nightly workflow fails when a workload passes one.

Left out: a budget for GitLab's own configuration, which has no baseline until the corpus
(gct-9t6) holds it.

## Capabilities

### New Capabilities

- `performance-budgets`: the workloads, their budgets and what enforces them.

### Modified Capabilities

- `cli`: `--debug-stages`.

## Impact

- `internal/engine`: an optional observer in `Options`; the engine still reads no clock.
- `internal/cli`, `internal/bench`, `mise.toml`, `.github/workflows/bench.yml`.
- No new dependency; no change to the data model, the stage order or any default output.
- Bead: gct-1is.
