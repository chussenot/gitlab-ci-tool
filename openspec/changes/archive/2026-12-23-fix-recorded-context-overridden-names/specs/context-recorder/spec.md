## MODIFIED Requirements

### Requirement: A recorded context gives GitLab's pipeline
On every recorded pipeline of the test suite, `simulate` with the context recorded from the environment GitLab gives a job SHALL give the recorded pipeline or an undecided one, never another: as printed, with the values asked for, and once completed by hand. For any other pipeline, only what the requirements of this specification say of each fact SHALL be guaranteed: a variable of the project that nothing in the job contradicts can still be taken for GitLab's.

#### Scenario: Values left out
- **WHEN** a case's rules read a project variable that is recorded by name
- **THEN** the simulated pipeline is undecided and names the variable

#### Scenario: A file completed by hand
- **WHEN** the values, inputs, diffs and scoped variables of a case are added and `not_known` is removed
- **THEN** the simulated pipeline is the recorded one, or undecided

### Requirement: The recorded file says what a job cannot see
The file SHALL have `not_known` with the names of the three facts that no job sees, and standard error SHALL say how to complete the file or to say that there are none. `CI_PIPELINE_NAME` and `CI_PIPELINE_CREATED_AT` SHALL be recorded by key when the job has them, with a note, and naming one of them or a variable of the job in `--value` or `--masked-value` SHALL be an error: a job cannot tell a variable of the project from GitLab's own.

#### Scenario: A pipeline with a name
- **WHEN** the job has `CI_PIPELINE_NAME`
- **THEN** the file has `{"key": "CI_PIPELINE_NAME"}`, its value is nowhere in it, and standard error names it

#### Scenario: A pipeline without a name
- **WHEN** the job does not have `CI_PIPELINE_NAME`
- **THEN** the name is not in the file, and rules read null

## ADDED Requirements

### Requirement: A field is recorded only when its sources agree
A variable of the project replaces the predefined one of its name in a job. A field SHALL be recorded only when the other variables of the job that carry the same fact, and the commit checked out, agree with it. Otherwise it SHALL be left out, or named in `not_known` when it is the pipeline's source or ref; the variables derived from it SHALL have only a `key`; and standard error SHALL name the variables, without choosing one.

#### Scenario: A project variable named as the branch's
- **WHEN** the job of a push to `main` has `CI_COMMIT_BRANCH=other` and `CI_COMMIT_REF_NAME=main`
- **THEN** `not_known` has `pipeline_ref`, standard error names both variables, and `simulate` leaves a job with `only: [main]` undecided

#### Scenario: Another commit
- **WHEN** `CI_COMMIT_SHA` names a commit that is not the one checked out
- **THEN** the file has no `project.sha` and no `changed_paths`, and the commit's message is recorded by key

#### Scenario: Another source
- **WHEN** the job of a scheduled pipeline has `CI_PIPELINE_SOURCE=push`
- **THEN** `not_known` has `pipeline_source`
