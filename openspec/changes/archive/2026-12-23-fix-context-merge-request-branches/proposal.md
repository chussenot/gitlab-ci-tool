# Proposal: a merge request's branches may be gone

## Why

The reader refused `null` in `diffs` for a merge request's source and target branches (bead
`gct-q5xd`). GitLab keeps merge requests whose branch was deleted, and a fork's source branch is
not in the target project, so the refusal turned away real pipelines.

## What Changes

- `null` for a merge request's source or target branch is read as "the ref does not resolve".
- The recorder still cannot record it; the shared table says so.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `evaluation-context`: which refs `diffs` cannot say are gone.
