# Tasks

The change is one bead, `gct-vsc.15`.

## 1. Blank strings (gct-vsc.15)

- [x] 1.1 Use `rstr.Blank` for documents, files and entries; verify with `yaml/blank-document-*`, `include/local-file-of-*`, `keywords/blank-*`, `keywords/tags-50-with-*` and `reference/invalid-scalar-n*`
- [x] 1.2 Use it for expressions, variables and masking; verify with `rules/if-n*-value`, `simulate/variables-n*-key`, `variables/environment-expands-to-*` and `include-forms/variables-masked-nbsp`
- [x] 1.3 Strip the name an input's `default` reads as Ruby does; verify with `inputs/default-block-strip-*`
- [x] 1.4 Write a no-break space in the fuzzer's scalars; verify with a run of 60,000 inputs
