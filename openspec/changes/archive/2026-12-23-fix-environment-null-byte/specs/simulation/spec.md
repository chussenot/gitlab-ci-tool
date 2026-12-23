## ADDED Requirements

### Requirement: A null byte in an environment name is a crash
When the expanded name of a job's environment holds a null byte, the outcome SHALL be `crash`, with the Ruby error in `errors`, a null `message` and `RUL010`, whatever the errors of the jobs, if GitLab builds the job's variables. It does so for a job that is created, and for any other whose rules evaluate an `if` or `only:variables`, or a `changes` or `exists` that refers to a variable. When that is not known, the outcome SHALL be `undecided`.

#### Scenario: Created job
- **WHEN** a created job has `environment: $E` and `E` is `"a\0b"`
- **THEN** the outcome is `crash` and `simulate` exits 1 (fixture `variables/environment-null-byte-inside`; beside an error, `variables/environment-null-byte-beside-error`)

#### Scenario: Job left out by an expression
- **WHEN** an `if` without any variable leaves that job out
- **THEN** the outcome is `crash` (fixture `variables/environment-null-byte-if-false`)

#### Scenario: Job left out without its variables
- **WHEN** `when: never`, or a glob without a reference, leaves that job out
- **THEN** the outcome is that of the other jobs (fixture `variables/environment-null-byte-not-read`)

## MODIFIED Requirements

### Requirement: The pipeline has one outcome
The output SHALL give one outcome: `created`; `filtered_by_workflow_rules` or `filtered_by_rules`, GitLab's failure reasons, which a recording holds as a value, with GitLab's message; `config_error`, with GitLab's messages; `crash`; or `undecided`. While any job is undecided the outcome SHALL be `undecided`, unless a decided job makes it `config_error` or `crash` whatever the others do.

#### Scenario: Created
- **WHEN** at least one job outside `.pre` and `.post` is created, not already failed, and there is no error
- **THEN** the outcome is `created` (fixture `simulate/created`)

#### Scenario: Only .pre and .post jobs left
- **WHEN** rules drop every job except one in `.pre`
- **THEN** the outcome is `filtered_by_rules` with `The resulting pipeline would have been empty. Review the rules configuration.` (fixture `simulate/only-pre-post`)

### Requirement: Exit codes say whether the question was answered
`simulate` SHALL exit 0 when every decision was made, whether or not a pipeline or a job is created; 1 on a certain error GitLab would report (an invalid configuration, refused pipeline variables, or a `config_error` while seeding) or a `crash`; 2 when something is undecided or was not checked and no error is certain; 3 on a usage or internal error.

#### Scenario: Filtered pipeline
- **WHEN** `workflow:rules` excludes the pipeline
- **THEN** the output says so and `simulate` exits 0 (golden `simulate-workflow-filtered`)

#### Scenario: Undecided job
- **WHEN** one job's rule reads a fact the context does not give
- **THEN** the other jobs are decided, that job is `undecided`, and `simulate` exits 2 (golden `simulate-undecided-labels`)
