# Tasks

The change is one bead, `gct-vsc.3`.

## 1. The field (gct-vsc.3)

- [x] 1.1 Read `not_known` in `internal/evalctx`; refuse it in `tools/oracle/lib/context.rb`; verify with rows of the shared table

## 2. What reads it (gct-vsc.3)

- [x] 2.1 Leave an entry file that declares inputs undecided when they are not known; verify with and without `spec:inputs`
- [x] 2.2 Leave the names a scoped variable could set undecided in a job with an environment; verify the jobs without one, `workflow:rules`, and a pipeline variable
- [x] 2.3 Withhold the text of an include error a masked value could be in; verify that the outcome stays

## 3. The recorder (gct-vsc.3)

- [x] 3.1 Write `not_known` and record the two pipeline names by key, with notes; verify `--value` on them
- [x] 3.2 Remove the exceptions of the proof; verify that each of the 234 pipelines is the same or undecided

## 4. Documentation (gct-vsc.3)

- [x] 4.1 Document the field, how to complete a recorded file and the notes; verify `mise run check-docs` and `mise run docs-build`
