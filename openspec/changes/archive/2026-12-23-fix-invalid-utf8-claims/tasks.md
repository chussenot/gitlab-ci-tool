# Tasks

The change is one bead, `gct-vsc.14`.

## 1. Files that are not valid UTF-8 (gct-vsc.14)

- [x] 1.1 Hold the answer for every include path; verify with `TestFileNotUTF8` and `TestTemplateBundleFiles`
- [x] 1.2 Correct the diagnostic's text and the pages; verify with `mise run diag-docs-check` and `mise run compat-matrix-check`
- [x] 1.3 List the crash codes; verify against the codes with `Crash` in `internal/diag/registry.go`
