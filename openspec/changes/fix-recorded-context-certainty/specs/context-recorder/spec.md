## ADDED Requirements

### Requirement: The recorded file says what a job cannot see
The file SHALL have `not_known` with `inputs` and `environment_scoped_variables`, and standard error SHALL say how to complete the file or to say that there are none. `CI_PIPELINE_NAME` and `CI_PIPELINE_CREATED_AT` SHALL be recorded by key when the job has them, with a note, and naming one in `--value` or `--masked-value` SHALL be an error: a job cannot tell a variable of the project from GitLab's own, which rules do not see.

#### Scenario: A pipeline with a name
- **WHEN** the job has `CI_PIPELINE_NAME`
- **THEN** the file has `{"key": "CI_PIPELINE_NAME"}`, its value is nowhere in it, and standard error names it

#### Scenario: A pipeline without a name
- **WHEN** the job does not have `CI_PIPELINE_NAME`
- **THEN** the name is not in the file, and rules read null

## MODIFIED Requirements

### Requirement: A fact the job cannot see is not known
A fact that the environment does not determine SHALL be left out of the file or marked as not known, and never guessed. Of these, `changed_paths`, a predefined value that may be null or empty, a value refused, the inputs, environment-scoped variables and variables named as those of a job SHALL be named on standard error.

#### Scenario: A shallow clone
- **WHEN** the clone does not have the commit `CI_COMMIT_BEFORE_SHA`
- **THEN** the file has no `changed_paths`, and standard error says why

#### Scenario: The first push of a branch
- **WHEN** `CI_COMMIT_BEFORE_SHA` is zeros in a push to a branch
- **THEN** `changed_paths` is null: GitLab has no diff

### Requirement: A recorded context gives GitLab's pipeline
On every recorded pipeline, `simulate` with the context recorded from the environment GitLab gives a job SHALL give the recorded pipeline or an undecided one, never another: as printed, with the values asked for, and once completed by hand. There SHALL be no exception.

#### Scenario: Values left out
- **WHEN** a case's rules read a project variable that is recorded by name
- **THEN** the simulated pipeline is undecided and names the variable

#### Scenario: A file completed by hand
- **WHEN** the values, inputs, diffs and scoped variables of a case are added and `not_known` is removed
- **THEN** the simulated pipeline is the recorded one, or undecided
