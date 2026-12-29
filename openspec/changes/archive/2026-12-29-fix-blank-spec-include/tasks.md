# Tasks

The change is one bead, `gct-vsc.24`.

## 1. Blank spec:include (gct-vsc.24)

- [x] 1.1 Test the entry's value, not the text; verify with `header/spec-include-blank-string`, `header/spec-include-blank-string-and-inputs` and `header/spec-include-empty-list-and-inputs`
- [x] 1.2 Fetch what the oracle reads in `tools/oracle/setup`; verify that it reads the same files as a run over the whole corpus
- [x] 1.3 List the refusal of a numeric `release:ref` in `tools/difffuzz/known.txt`
- [x] 1.4 Verify with the fuzzer: seed 1, at least 60,000 inputs, 0 divergences
