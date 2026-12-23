# context-recorder Specification

## Purpose

Defines `record-context`, which writes a `--context` file from the environment of a CI job: what it
records, what it never records, and what it says it left out.

## Requirements

### Requirement: record-context prints a context file from the job's environment
`record-context` SHALL read the environment it runs in and print on standard output a context file that `--context` accepts unchanged, and nothing else. It SHALL use no network. An environment without `GITLAB_CI`, `CI_JOB_ID` and `CI_PIPELINE_SOURCE`, one with `CI_ENVIRONMENT_NAME`, or one whose pipeline is not simulated SHALL be an error (exit 3) with nothing on standard output.

#### Scenario: A push to a branch
- **WHEN** it runs in a job of a push to `feature`
- **THEN** the file has `"pipeline": {"source": "push", "branch": "feature"}` with the protection of the ref, and exit code 0

#### Scenario: Outside a job
- **WHEN** it runs where `CI_JOB_ID` is not set
- **THEN** it says that this is not the environment of a GitLab CI job and exits 3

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

### Requirement: A credential is never recorded
The names of a fixed list of credentials SHALL NOT be in the file, and naming one in `--value` or `--masked-value` SHALL be a usage error. A value that contains the value of one of them, of 8 characters or more, SHALL NOT be recorded, wherever it comes from. No message SHALL hold a value of the environment that was refused.

#### Scenario: The job token
- **WHEN** the job has `CI_JOB_TOKEN`, and `CI_REPOSITORY_URL` that holds it
- **THEN** neither the names nor the token are in the file

#### Scenario: A token in a commit message
- **WHEN** the value of `CI_COMMIT_MESSAGE` contains the job token
- **THEN** `CI_COMMIT_MESSAGE` is not in the file, and standard error names it

### Requirement: Any other variable is recorded by name
A variable that is neither predefined nor added for a job SHALL be recorded as an entry with only its `key`. `--value NAME` (repeatable) SHALL record its value, and `--masked-value NAME` SHALL record it with `"masked": true`. A name the job does not have, a file variable, a value that cannot be masked or one that holds that of a variable recorded by name SHALL be an error without the value. A text people write that contains the value of a variable recorded by name SHALL be left out.

#### Scenario: A project variable
- **WHEN** the job has `DEPLOY=production` and no flag names it
- **THEN** the file has `{"key": "DEPLOY"}` and `production` is nowhere in it

#### Scenario: A value asked for
- **WHEN** the command has `--value DEPLOY`
- **THEN** the entry has the value `production`

### Requirement: A fact the job cannot see is not known
A fact that the environment does not determine SHALL be left out of the file or marked as not known, and never guessed. Of these, `changed_paths`, a predefined value that may be null or empty, a value refused, the inputs, environment-scoped variables and variables named as those of a job SHALL be named on standard error.

#### Scenario: A shallow clone
- **WHEN** the clone does not have the commit `CI_COMMIT_BEFORE_SHA`
- **THEN** the file has no `changed_paths`, and standard error says why

#### Scenario: The first push of a branch
- **WHEN** `CI_COMMIT_BEFORE_SHA` is zeros in a push to a branch
- **THEN** `changed_paths` is null: GitLab has no diff

### Requirement: A recorded context gives GitLab's pipeline
On every recorded pipeline of the test suite, `simulate` with the context recorded from the environment GitLab gives a job SHALL give the recorded pipeline or an undecided one, never another: as printed, with the values asked for, and once completed by hand. For any other pipeline, only what the requirements of this specification say of each fact SHALL be guaranteed: a field can still come from a variable of the project that nothing in the job contradicts.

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

### Requirement: A text is recorded only as rules read it
The runner replaces a `$NAME` in the texts people write, and rules read it as written. Such a text SHALL be recorded with its value only when it certainly held no reference: the project's title; the commit's texts and the tag's when their git object has the same, in valid UTF-8 without `$` and `%`; or one named in `--value` or `--masked-value`. Any other that is not empty where GitLab may have none SHALL be recorded by key, and named on standard error.

#### Scenario: A commit message without a reference
- **WHEN** the clone has the commit, and it holds no `$` and no `%`
- **THEN** `CI_COMMIT_MESSAGE` is recorded with its value

#### Scenario: A commit message with a reference
- **WHEN** the message of the commit is `Fix $NOPE`, and the job has `Fix `
- **THEN** the file has `{"key": "CI_COMMIT_MESSAGE"}`, and standard error names it

#### Scenario: A merge request's title
- **WHEN** the job has `CI_MERGE_REQUEST_TITLE` and no flag names it
- **THEN** the file has only its key, and `--value CI_MERGE_REQUEST_TITLE` records the value

#### Scenario: A project variable named as the commit's message
- **WHEN** the message of the commit is `Fix it`, and the job has `CI_COMMIT_MESSAGE=other`
- **THEN** the file has `{"key": "CI_COMMIT_MESSAGE"}`, and standard error names it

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

### Requirement: A predefined variable is GitLab's only when something shows it
An entry with the value of a predefined variable SHALL have `"origin": "predefined"` only when the clone has the same text, or when `--value` or `--masked-value` names it; without it, `not_known` SHALL leave undecided what reads the name. Two variables of which GitLab makes one from the other (the server's and the projects' URLs, the registry's image, the version's parts) SHALL be recorded by key when they disagree, and standard error SHALL name them.

#### Scenario: The configuration sets the name too
- **WHEN** the job has `CI_REGISTRY=a`, the configuration has `variables: {CI_REGISTRY: b}`, and a rule reads `$CI_REGISTRY`
- **THEN** `simulate` leaves the job undecided and names the variable

#### Scenario: A value that referred to another variable
- **WHEN** the project's `CI_REGISTRY` is `$NAME.example.com`, the job has `a.example.com`, and a rule compares with it
- **THEN** `simulate` leaves the job undecided, as GitLab compares `$NAME.example.com`

#### Scenario: A value asked for
- **WHEN** the command has `--value CI_REGISTRY`
- **THEN** the entry has the origin `predefined`, and a rule that reads the name is decided

#### Scenario: Two URLs that disagree
- **WHEN** the job has `CI_SERVER_URL=https://a` and `CI_API_V4_URL=https://b/api/v4`
- **THEN** the file has only the `key` of both, and standard error names them
