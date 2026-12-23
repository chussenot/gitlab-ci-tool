# Proposal: a recorded predefined variable is GitLab's only when something shows it

## Why

A variable of the project can replace any predefined one in a job. Since `gct-vsc.16` a field is stated only
when its sources agree, but a name without a field was still recorded as GitLab's own. `simulate` then gave a
wrong pipeline with exit 0 in two ways (bead `gct-vsc.17`): when the configuration sets the same name, as the
project's variable wins over it and GitLab's does not; and when the project's value refers to another variable,
as rules read `$HOST/app` and the job has `example.com/app`.

## What Changes

- **`variables_named_like_job_variables`** in `not_known`, which the recorder always writes, now speaks for
  every predefined name: what reads an entry without `origin` is undecided, and so is what reads a name that the
  configuration sets and GitLab too.
- **`"origin": "predefined"`** settles an entry. The recorder writes it for the texts that the commit or the
  tag in the clone shows to be the same, and for a name given to `--value`.
- **Pairs** of variables of which GitLab makes one from the other (the URLs, the registry's image, the parts of
  the version) are recorded by key when they do not agree, and a note names the pair.

Left out: a variable of the project that replaces one a field is recorded from, with the same value or one that
nothing contradicts, and refers to another. The how-to says so.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `context-recorder`: when a predefined variable is certain.
- `evaluation-context`: what `variables_named_like_job_variables` makes undecided.

## Impact

`internal/evalctx`, `internal/vars`, the how-to and the reference. No field, no name and no origin is added to
the context file, and a file without the name in `not_known` keeps its meaning.
