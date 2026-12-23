# Tasks

The change is one bead, `gct-vsc.8`.

## 1. The names of a job (gct-vsc.8)

- [ ] 1.1 Read `variables_named_like_job_variables` in `internal/evalctx`; verify with rows of the shared table, on both readers
- [ ] 1.2 Leave what reads such a name undecided, in rules and in includes; verify the precedence, `workflow:rules`, and a variable that only refers to one
- [ ] 1.3 Write it in each recording, and record by key the names only some jobs have; verify that a name the job does not have is not in the file

## 2. The texts (gct-vsc.8)

- [ ] 2.1 Read the commit and the tag object in the clone; verify a message with and without a reference, an annotated and a lightweight tag, and no clone
- [ ] 2.2 Record by key a text that may have been changed, with a note; verify each of the names

## 3. The proof and the documentation (gct-vsc.8)

- [ ] 3.1 Give the proof the texts as the runner does; verify that each of the 234 pipelines is the same or undecided
- [ ] 3.2 Document the name, the entries and the notes; verify `mise run check-docs` and `mise run docs-build`
