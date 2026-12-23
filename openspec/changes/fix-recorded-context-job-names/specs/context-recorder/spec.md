## MODIFIED Requirements

### Requirement: Only what exists at pipeline creation is recorded
A predefined variable SHALL be recorded with its value only when it is in the tool's table of predefined names and GitLab sets it for the whole pipeline, or names the pipeline's user. Such a pipeline variable that the job does not have SHALL be recorded as null. A variable GitLab or the runner sets for every job SHALL be left out. One of the table that only some jobs have SHALL be recorded by key when the job has it, with a note, unless every rule reads that value.

#### Scenario: No open merge request
- **WHEN** the job has no `CI_OPEN_MERGE_REQUESTS`
- **THEN** the file has that key with the value null

#### Scenario: A variable of the job
- **WHEN** the job has `CI_JOB_NAME` and `CI_RUNNER_ID`
- **THEN** neither name is in the file

#### Scenario: A variable of some jobs
- **WHEN** the job has `CI_NODE_INDEX`
- **THEN** the file has `{"key": "CI_NODE_INDEX"}`, and standard error names it

### Requirement: The recorded file says what a job cannot see
The file SHALL have `not_known` with its three names, and standard error SHALL say how to complete the file or to say that there are none. `CI_PIPELINE_NAME` and `CI_PIPELINE_CREATED_AT` SHALL be recorded by key when the job has them, with a note, and naming one of them or a variable of the job in `--value` or `--masked-value` SHALL be an error: a job cannot tell a variable of the project from GitLab's own.

#### Scenario: A pipeline with a name
- **WHEN** the job has `CI_PIPELINE_NAME`
- **THEN** the file has `{"key": "CI_PIPELINE_NAME"}`, its value is nowhere in it, and standard error names it

#### Scenario: A pipeline without a name
- **WHEN** the job does not have `CI_PIPELINE_NAME`
- **THEN** the name is not in the file, and rules read null

## ADDED Requirements

### Requirement: A text is recorded only as rules read it
The runner replaces a `$NAME` in the texts people write, and rules read it as written. Such a text SHALL be recorded with its value only when it certainly held no reference: the project's title; the commit's texts and the tag's when their git object is valid UTF-8 without `$` and `%`; or one named in `--value` or `--masked-value`. Any other that is not empty where GitLab may have none SHALL be recorded by key, and named on standard error.

#### Scenario: A commit message without a reference
- **WHEN** the clone has the commit, and it holds no `$` and no `%`
- **THEN** `CI_COMMIT_MESSAGE` is recorded with its value

#### Scenario: A commit message with a reference
- **WHEN** the message of the commit is `Fix $NOPE`, and the job has `Fix `
- **THEN** the file has `{"key": "CI_COMMIT_MESSAGE"}`, and standard error names it

#### Scenario: A merge request's title
- **WHEN** the job has `CI_MERGE_REQUEST_TITLE` and no flag names it
- **THEN** the file has only its key, and `--value CI_MERGE_REQUEST_TITLE` records the value
