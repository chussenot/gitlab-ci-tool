# Proposal: record a context file from a real pipeline

## Why

`simulate` answers for the pipeline a context file describes, and today the user writes that file by
hand: up to 140 predefined variables, and facts such as the changed paths
([CLI reference](../../../docs/reference/cli.md#context-file)). A hand-written context is where wrong
answers will come from.
[ADR-0009](../../../docs/explanation/decisions/0009-scope-config-processing-vs-pipeline-simulation.md)
expects a context "that the tool records from a real pipeline"; the owner decided (2026-12-23, bead
`gct-n9i`) to build it after slice 5, first as a job the user adds to a pipeline: no network access in
the tool, no token, any GitLab.

## What Changes

- **`record-context`**: run inside a CI job, it reads the job's environment and the job's clone and
  prints a context file on standard output. What it left out goes to standard error, by name.
- **An allowlist**: only the predefined variables of the tool's own table that GitLab has set when it
  creates the pipeline are recorded with their values. Any other variable is recorded by its name
  alone, unless the user names it with `--value` or `--masked-value`. A fixed list of credentials is never recorded.
- **The context file** (still `gitlab-ci-tool/context/v1`): an entry of `variables` that has only a
  `key` says that the variable may be set and its value is not known. Without it, a recorded file
  would say that the project's variables do not exist, and `simulate` would answer wrongly.
- **The oracle prints job environments**: `tools/oracle/oracle job-env`, for the proof.
- **A how-to page** with the job, and the reference of the command.

Left out: reading a pipeline through GitLab's API (it needs the network, a decision of its own);
the diffs of `changes:compare_to`, pipeline inputs and environment-scoped variables, which no job
variable gives.

## Capabilities

### New Capabilities

- `context-recorder`: the `record-context` command: what it records, what it never records, and what
  it says it left out.

### Modified Capabilities

- `evaluation-context`: a variable entry without a value.

## Impact

`internal/evalctx` (the recorder beside the reader and the table it derives from), `internal/vars`,
`internal/cli`, `internal/source/gitrepo` (the changed paths between two commits), `tools/oracle`
(its context reader refuses the new entry, as a recording needs the value). No new dependency; no recorded case changes; every existing context file keeps its meaning.
