# Proposal: a field of a recorded context is stated only when its sources agree

## Why

GitLab reserves no variable name. A variable of the project named `CI_COMMIT_BRANCH` replaces the
predefined one in the job, and `record-context` wrote its value in `pipeline.branch`. `only: [main]`
compares with the pipeline's ref, so `simulate` decided it on the wrong branch, with exit 0 (bead
`gct-vsc.16`). The same holds for each variable a field is recorded from.

## What Changes

- **Each field is compared with the other sources of the same fact** that the job has: other predefined
  variables, and the commit checked out in the clone. When they disagree the field is not stated, the
  variables derived from it are recorded by key, and a note names the variables.
- **`pipeline_source` and `pipeline_ref`**, two names of `not_known`, for the two facts a `pipeline` cannot
  leave out. What reads the source or the ref is then undecided.
- **`CI_PROJECT_CLASSIFICATION_LABEL`** is a text people write: it is recorded by key.
- The requirement on the proof says what is shown and what holds by construction.

Left out: variables that nothing in the job contradicts (`CI_MERGE_REQUEST_TARGET_BRANCH_NAME`, a source
`web` given as `push`). The how-to lists them.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `context-recorder`: when a field is stated; what the proof shows.
- `evaluation-context`: the two names, and what they make undecided.

## Impact

`internal/evalctx`, `internal/rules`, `internal/vars`, `internal/cli`, the shared table, ADR-0009, the how-to and the
reference. In the JSON of `simulate`, `context.source` and `context.ref` can be `null`. The Ruby reader already
refuses any name in `not_known`. No new dependency, no recorded case changes, and a file written by hand
keeps its meaning.
