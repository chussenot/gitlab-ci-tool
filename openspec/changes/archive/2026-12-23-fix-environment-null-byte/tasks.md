# Tasks

The change belongs to the bead `gct-vsc.15`.

## 1. The crash on an environment name (gct-vsc.15)

- [x] 1.1 Raise as PostgreSQL's quoting does in the recorder, and record `crash`; verify with `tools/oracle/test/runner_test.rb`
- [x] 1.2 Give the outcome `crash` and `RUL010`; verify with `variables/environment-expands-to-null-byte`, `variables/environment-null-byte-*` and `TestRun`
