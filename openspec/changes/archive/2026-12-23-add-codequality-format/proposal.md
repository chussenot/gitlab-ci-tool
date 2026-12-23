# Proposal: `check --format codequality`

## Why

A job can publish a Code Quality report (`artifacts:reports:codequality`) and GitLab then
shows its entries in merge requests. `check` already has a position and a code for almost
every diagnostic, so it only lacks the format.

## What Changes

- **`check --format codequality`**: a JSON array with one entry per diagnostic, in the shape
  the pinned GitLab validates (`app/validators/json_schemas/codeclimate.json`). Exit codes
  and every other format are unchanged.

## Impact

- `cli` capability; `internal/render`, `internal/cli`.
- Other commands keep their formats: only `check` prints diagnostics as its answer.
