# Proposal: no null diff for a ref that resolves

## Why

The context reader accepted `null` in `diffs` for the pipeline's own ref and a merge request's
branches, and then answered `rules:changes:compare_to is not a valid ref` for them (bead
`gct-q5xd`). GitLab creates no pipeline for a ref that does not resolve, and the recorder refuses
such a context.

## What Changes

- `null` is a usage error for `HEAD`, the pipeline's branch or tag, a merge request's source and
  target branches and its `refs/merge-requests/<iid>/head`, as it was for a given default branch.
- No default branch is assumed: `{"main": null}` without `project.default_branch` is still read.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `evaluation-context`: which refs `diffs` cannot say are gone.
