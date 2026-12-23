# Tasks

The change is one bead, `gct-vsc.2`.

## 1. The schema (gct-vsc.2)

- [x] 1.1 Read an entry with only a `key` as a variable that is not known, in `internal/evalctx` and `internal/vars`; refuse it in `tools/oracle/lib/context.rb`; verify with rows of the shared table

## 2. The recorder (gct-vsc.2)

- [x] 2.1 Write the conversion in `internal/evalctx`, from the table and the secret list; verify that no listed name, and no value that was not asked for, is in its output
- [x] 2.2 Read the changed paths between two commits in `internal/source/gitrepo`; verify an update, an unknown commit and an empty diff
- [x] 2.3 Add the `record-context` command; verify its output, its notes and its usage errors

## 3. The proof (gct-vsc.2)

- [x] 3.1 Add `oracle job-env` and commit what it prints for the recorded pipelines; verify that `simulate` with the recorded contexts gives GitLab's pipelines, or is undecided when values are missing

## 4. Documentation (gct-vsc.2)

- [x] 4.1 Document the command and the entry in the CLI reference, and the job in a how-to page; verify `mise run check-docs` and `mise run docs-build`
