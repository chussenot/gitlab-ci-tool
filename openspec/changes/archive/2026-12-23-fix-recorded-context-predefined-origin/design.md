# Design: a recorded predefined variable is GitLab's only when something shows it

## Context

Upstream lines are of the pin. The last variable of a name wins: the predefined ones, the YAML's, then those of
the instance, group, project, pipeline and schedule (`lib/gitlab/ci/variables/builder.rb:20-59`). Rules read the
value as it is written (`lib/gitlab/ci/variables/collection.rb`, `[]`); the job has it expanded.

## Decisions

### D1. The value in the job does not tell

A value without `$` can come from `$HOST/app`: the job has the result, and rules read the reference. So "no `$`
in the job, and the configuration does not set the name" does not prove that both origins give the same
pipeline. No name without a witness outside the variables is certain.

### D2. The name in `not_known` that is there

The recorder always writes `variables_named_like_job_variables`, for names a job hides, and the user already
looks for such variables before removing it. It is the same question for every name GitLab sets, so the same
answer settles it. *Rejected:* recording these names by key, which loses the value the user would have to give
again; a new name in `not_known`, which asks the same question twice.

### D3. What stays certain

- A name the fields give, whose witnesses agree, unless the configuration sets it: a variable of the project
  with GitLab's own value still wins over the configuration's.
- A name the job does not have: the project has none either.
- A text equal to that of the git object, which is no variable, and holds no `$` and no `%`.
- An entry with its `origin`: the user says it, in the file or with `--value`.

### D4. Pairs are compared, not trusted

Two variables that do not agree are recorded by key, whichever is wrong. Two that agree stay undecided: the
project can set `CI_REGISTRY_IMAGE` to `$CI_REGISTRY/$CI_PROJECT_PATH`.

## Risks / Trade-offs

- [More recorded contexts are undecided until the user removes the name] → of 261 recorded pipelines, 7 as
  printed and 8 with the values asked for; none once completed. Each reads such a name.
- [An instance where a pair differs without any such variable] → an entry by key, and a note; never a wrong one.
