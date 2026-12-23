# Proposal: drift pipeline

## Why

The tool reproduces one pinned GitLab version. Nothing tells the maintainers what a newer
GitLab would change before somebody moves the pin
([testing.md §6](../../../docs/explanation/testing.md#6-drift-and-re-recording), bead `gct-utl`).

## What Changes

- **`tools/oracle/drift`** (`mise run drift -- <step> --ref <tag>`): one command per step of
  testing.md §6, each writing `<step>.json` and `<step>.md`, and a `summary` step that joins them.
- **`tools/upstream diff --trees OLD NEW`**: the mapped upstream files that differ between two
  source trees, without git.
- **`.github/workflows/oracle-drift.yml`**: weekly and on demand; the summary goes to the job
  summary and the results to an artifact.
- **The oracle's sparse checkout** gains `app/services/ci`, so the upstream map can list
  `pipeline_trigger_service.rb`.
- **A how-to**, "Move the GitLab pin".

## Capabilities

### New Capabilities
- `drift-pipeline`: what a newer GitLab would change, reported without changing the repository.

## Impact

Tooling and documentation only. No recorded case, tool behaviour or Go dependency changes.
