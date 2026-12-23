# Design: a recorded context never gives a wrong pipeline as certain

## Context

A fact of the context is given, absent or unknown (`evalctx.Fact`), and what reads an unknown one is
undecided. Today three facts a job cannot see are read as absent. Upstream lines are of the pin.

## Decisions

### D1. One field, `not_known`

`"not_known": ["inputs", "environment_scoped_variables"]`. A name is removed when the file has the
facts, or to say that there are none. Without the field nothing changes for a file: `inputs` left out
is still "none given", and a scoped variable no entry gives still does not exist. An older build
refuses the field by name rather than misread the file, so the schema stays `v1` (ADR-0009, amendment
of 2026-12-22). `inputs` in both places is a contradiction, so a usage error. Scoped entries beside
the name are accepted: they may be a part of them. The Ruby reader refuses the field, as it does an
entry with only a key: a recording needs the facts.

*Rejected:* `"inputs": null` for "not known": it means "none" today. An entry `{"key": "*"}`: a file may
hold it today.

### D2. Inputs

`simulate` today passes absent inputs as none, so each `spec:inputs` takes its default. With `inputs` not
known, the entry file is not loaded when its header declares an input (its `spec:include` files
counted): the same path as `expand_vars` on a variable that is not known, a `RUL007` and exit 2.
Interpolation is textual and can change any key, so nothing after it could be kept.

A header without inputs, or no header, stays certain. GitLab refuses inputs such a file does not
declare, so the recorded pipeline had none. This holds for the configuration of the recorded commit;
the how-to says to use that commit.

### D3. Environment-scoped variables

Where GitLab reads them:

- `workflow:rules` never: `Build::Context::Global` uses a stub build without an environment
  (`lib/gitlab/ci/build/context/global.rb:16-34`).
- Includes never: `config_variables` passes `environment: nil` (`lib/gitlab/ci/variables/builder.rb:92-101`).
- Job rules of a job with an environment: `lib/gitlab/ci/build/context/build.rb:25-48` expands the name with
  the variables the job has without one, then `scoped_variables_for_pipeline_seed`
  (`builder.rb:62-90`) reads group and project variables with `for_environment`
  (`builder.rb:326-346`, `app/models/concerns/has_environment_scope.rb:74-80`).

What they win over. The last variable of a key wins (`variables/collection.rb:89-91`), and the order
is predefined, YAML, user, instance, group, project, pipeline, schedule, release. Within the project's
(or one group's) the rows are ordered `*`, pattern, exact name (`has_environment_scope.rb:34-40`). So
a scoped variable hides an unscoped one of its name, one of the YAML, and a predefined one: GitLab
reserves no name. Only a pipeline, schedule or release variable wins over it.

The rule is therefore: with `environment_scoped_variables` not known, in a job whose environment is
not known to be empty, every name is unknown unless a pipeline, schedule or release variable gives it.
It is one element of the job's variable collection, at the place of the project's variables, that
answers for every name. Jobs without an environment, `workflow:rules` and includes do not have it.

A narrower rule, only the names the file does not define, is not sound: a scoped `DEPLOY` hides the
recorded one, and a scoped `CI_COMMIT_BRANCH` GitLab's. This makes a rule as common as
`$CI_COMMIT_BRANCH == "main"` undecided in a deployment job, until the user removes one word from the
file.

A scoped value can also refer back to the variable that reads it. GitLab then refuses the pipeline for
a circular reference, or for more than 10 MiB. So a variable of such a job that refers to another is
undecided too, as for a value given by key alone. A scoped variable nothing refers to is not looked at,
the shortcut `internal/simulate` already takes for any text that is not known.

### D4. `CI_PIPELINE_NAME` and `CI_PIPELINE_CREATED_AT`

GitLab sets both once the pipeline exists (`lib/gitlab/ci/variables/builder/pipeline.rb:52-53`), so rules
read null, unless the project has a variable of that name. The recorder dropped them because a job
always has the first kind. It now records by key the ones the job has, with a note that says when to
remove the entry. One the job does not have was set by nobody, and stays null. The reader drops a
predefined entry of these names, so `--value` on them would be lost: it is refused, and the message says
to write the entry with an `origin`.

A predefined variable whose value holds a credential was left out also when a field derives another
value for it. It then took the derived one. It is now recorded by key in that case.

### D5. The text of an include error

GitLab replaces the values of masked variables in the locations its include errors quote
(`lib/gitlab/ci/config/external/file/base.rb:251-254`). An entry with only a key does not say whether
GitLab masks it. So when an include or load error quotes a text a masked value could be in (8
characters without a space, or a non-ASCII `!!binary`, on which masking can raise), `simulate` keeps the
outcome `config_error`, gives no GitLab text, and reports the missing fact. `check` is unchanged.

### D6. The proof

`TestRecordedContextGivesThePipeline` runs three files for each pipeline: what the recorder prints with
names only; the same with the values, diffs and inputs; and the latter completed by hand with the
case's scoped variables and nothing left in `not_known`. Each is the same pipeline or undecided.

| Of 234 | Same | Undecided | Exception |
|---|---|---|---|
| Names only, before | 143 | 81 | 10 |
| Names only | 134 | 100 | 0 |
| With values, before | 210 | 22 | 2 |
| With values | 198 | 36 | 0 |
| Completed by hand | 212 | 22 | 0 |

With names only, 10 answers go from the same pipeline to undecided: 3 read `CI_PIPELINE_NAME` or
`CI_PIPELINE_CREATED_AT`, and 7 are an include or YAML error whose text a masked value could be in. With
values, 12 do: the same two reasons, 3 and 9. All of these are certain again in the completed file.

## Risks / Trade-offs

- [Rules of deployment jobs are undecided with every new recording] → the message, standard error and
  the how-to name the one line to edit. The test logs how many answers change.
- [A project variable named as one of a job's is still left out] → a note and the how-to; names such as
  `CI_JOB_NAME` are in many rules, so marking them all unknown would leave most recordings undecided.
