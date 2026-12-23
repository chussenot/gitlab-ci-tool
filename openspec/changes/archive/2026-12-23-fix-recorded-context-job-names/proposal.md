# Proposal: a recorded context says which names and texts a job cannot vouch for

## Why

Two facts of a file written by `record-context` can be wrong and look certain (bead `gct-vsc.8`):

1. The project can have a variable named like one GitLab or the runner sets for a job (`CI_JOB_NAME`,
   `CI_REGISTRY_USER`). Rules read the project's. The job cannot tell the two apart, so the recorder
   drops the name, and `simulate` takes GitLab's value, or none, for certain.
2. Rules read `Fix $NAME` in a commit message or a title as it is written. The job gets it with
   `$NAME` replaced, and that is what was recorded.

## What Changes

- **`variables_named_like_job_variables`**, a third name of `not_known`, which the recorder always
  writes. What reads a name that every job has is undecided until the user removes it. A variable
  that merely refers to one, such as `$CI_PROJECT_DIR/.cache`, stays certain as long as no rule reads
  it with its references replaced.
- **The names that only some jobs have** (`CI_JOB_MANUAL`, `CI_NODE_INDEX`, `KUBE_NAMESPACE`) are recorded by key
  when the job has them, with a note. A job that does not have one proves that the project has none.
- **A text people write** is recorded with its value only when it certainly holds no reference: git shows it
  for the commit's and the tag's, the format of the name for the project's title. The others are
  recorded by key, with a note; `--value NAME` records one.

Left out: `$NAME` in the name of a branch or of a tag, `CI_CONFIG_PATH` and `CI_PIPELINE_IID` (design, Risks).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `evaluation-context`: the third name of `not_known`, and what it makes undecided.
- `context-recorder`: what is written for a name of a job and for a text.
- `simulation`: the third name also leaves open whether a variable is masked.

## Impact

`internal/evalctx`, `internal/vars`, `internal/simulate`, `internal/source/gitrepo`, `internal/cli`, the proof in
`internal/compat`, the shared table, the how-to and the reference. The Ruby reader already refuses any
name in `not_known`. No new dependency, no recorded case changes, and a file written by hand keeps its meaning.
