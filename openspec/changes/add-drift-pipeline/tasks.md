# Tasks

One bead: `gct-utl`.

## 1. Drift pipeline (gct-utl)

- [x] 1.1 `tools/upstream diff --trees`; verify on made-up trees
- [x] 1.2 `tools/oracle/drift` and its unit tests; verify a run with the pin as both sides reports zero differences
- [x] 1.3 Add `app/services/ci` to the sparse set and the trigger service to the upstream map
- [x] 1.4 `.github/workflows/oracle-drift.yml`
- [x] 1.5 How-to "Move the GitLab pin", testing.md §6, harness.md; verify `mise run check`
