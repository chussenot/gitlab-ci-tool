# Tasks

The change is one bead, `gct-vsc.12`.

## 1. The report (gct-vsc.12)

- [x] 1.1 Print where the oracle's error was raised; verify in `tools/oracle/test/runner_test.rb`
- [x] 1.2 Group, minimise and write the refused inputs; verify in `tools/difffuzz/main_test.go`

## 2. The crashes (gct-vsc.12)

- [x] 2.1 Report the null byte of an include location; verify with `include/null-byte-*`
- [x] 2.2 Report the `options` without a size, and count the others; verify with `inputs/options-*` and `keywords/job-input-options-*`
- [x] 2.3 Report the null rule; verify with `include-forms/rules-null-rule-*` and `internal/rules`
- [x] 2.4 Flatten the `spec:include` list; verify with `header/spec-include-nested-list*`
- [x] 2.5 List the other groups of three runs in `tools/difffuzz/known.txt`, each with its reason
