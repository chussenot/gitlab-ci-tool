# Tasks

The change is one bead, `gct-vsc.16`.

## 1. The two names (gct-vsc.16)

- [x] 1.1 Read `pipeline_source` and `pipeline_ref` in `internal/evalctx`; verify with rows of the shared table, on both readers
- [x] 1.2 Leave what reads the source or the ref undecided; verify `only`, rules, and what stays certain

## 2. The recorder (gct-vsc.16)

- [x] 2.1 Compare each field with its witnesses; verify each variable a field is recorded from, replaced, through `simulate`
- [x] 2.2 Record the classification label by key
- [x] 2.3 Verify that no recorded pipeline has sources that disagree, and that the three figures of the proof do not change

## 3. Documentation (gct-vsc.16)

- [x] 3.1 Document the witnesses, the names and what cannot be detected; verify `mise run check-docs` and `mise run docs-build`
