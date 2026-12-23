# Proposal: the real-world corpus

## Why

Every case the tool is tested on was written or mined for a feature. Nothing runs it on whole
configurations that other people wrote
([testing.md §3](../../../docs/explanation/testing.md#3-where-cases-come-from)).

## What Changes

- **A manifest of pinned references** (`testdata/corpus/sources.json`): URL, commit, SPDX
  licence, entry files. No third-party file is stored in the repository (owner's decision).
- **`mise run corpus`** (`tools/corpus`) fetches them and runs `check` twice on each entry file.
- **A nightly workflow**, which also times GitLab's own configuration.

Left out: any expected verdict (no oracle for these files), a budget for GitLab's
configuration, and a run on pull requests.

## Capabilities

### New Capabilities

- `real-world-corpus`: the pinned sources, what a run asserts and when it runs.

## Impact

- `tools/corpus`, `testdata/corpus/sources.json`, `mise.toml`, `.github/workflows/corpus.yml`, docs.
- No new dependency; no change to the tool.
- Bead: gct-9t6.
