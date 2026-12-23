# Proposal: a recorded context never gives a wrong pipeline as certain

## Why

`record-context` writes what a CI job sees, and a job does not see everything GitLab creates its
pipeline with: not the pipeline's inputs, not the variables of an environment, and not whether
`CI_PIPELINE_NAME` is GitLab's or the project's. The file looks complete, so `simulate` takes the
defaults and "not set" for certain, and can give a pipeline GitLab did not create (bead `gct-vsc.3`).
Of the 234 recorded pipelines of the proof, 10 are exceptions with names only, and 2 with values.

## What Changes

- **`not_known`**, a new optional field of the context file: a list of `inputs` and
  `environment_scoped_variables`. The recorder always writes both; the user removes a name once the
  file has the facts, or when there are none. A file without the field keeps its meaning.
- **Inputs not known**: a configuration whose entry file declares `spec:inputs` is undecided.
- **Scoped variables not known**: in a job with an environment, a rule that reads a variable is
  undecided, unless a pipeline or schedule variable, which wins over a scoped one, gives it.
- **`CI_PIPELINE_NAME` and `CI_PIPELINE_CREATED_AT`** are recorded by key when the job has them, with a
  note; `--value` refuses them.
- **The text of an include error** is not certain when a variable given by key alone could be masked
  in it. The outcome stays certain.
- **The proof has no exception left.**

Left out: a flag of `record-context` that says there are none (the user edits one line); a project
variable named like one GitLab or the runner sets for a job (`CI_JOB_NAME`, `CI_REGISTRY_USER`), which
the recorder leaves out: standard error and the how-to say so.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `evaluation-context`: the field `not_known`.
- `context-recorder`: what it writes there, the two names, the proof.
- `simulation`: the error text that may hold a masked value.

## Impact

`internal/evalctx`, `internal/vars`, `internal/interp`, `internal/include`, `internal/simulate`,
`internal/compat` (the proof), `tools/oracle/lib/context.rb` (refuses the field: a recording needs the
facts), the shared table, the how-to and the reference. No new dependency, no recorded case changes.
