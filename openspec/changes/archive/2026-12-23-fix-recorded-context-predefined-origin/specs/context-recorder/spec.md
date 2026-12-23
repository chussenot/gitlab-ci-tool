## MODIFIED Requirements

### Requirement: A recorded context gives GitLab's pipeline
On every recorded pipeline of the test suite, `simulate` with the context recorded from the environment GitLab gives a job SHALL give the recorded pipeline or an undecided one, never another: as printed, with the values asked for, and once completed by hand. For any other pipeline, only what the requirements of this specification say of each fact SHALL be guaranteed: a field can still come from a variable of the project that nothing in the job contradicts.

#### Scenario: Values left out
- **WHEN** a case's rules read a project variable that is recorded by name
- **THEN** the simulated pipeline is undecided and names the variable

#### Scenario: A file completed by hand
- **WHEN** the values, inputs, diffs and scoped variables of a case are added and `not_known` is removed
- **THEN** the simulated pipeline is the recorded one, or undecided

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

## ADDED Requirements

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
