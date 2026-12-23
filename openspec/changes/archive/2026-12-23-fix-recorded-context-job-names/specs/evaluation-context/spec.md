## MODIFIED Requirements

### Requirement: The context says which facts it does not have
`not_known` (array, optional) SHALL name facts the file does not have: `inputs`, `environment_scoped_variables` and `variables_named_like_job_variables`. Another name, or `inputs` when the file has the field `inputs`, SHALL be a usage error. Without the field, or without a name in it, the file SHALL mean what it meant before: no input and no such variable but those it gives. The recorder of compatibility cases SHALL refuse the field.

#### Scenario: Another name
- **WHEN** the context has `"not_known": ["diffs"]`
- **THEN** the tool names `not_known[0]` and exits 3

#### Scenario: There are none
- **WHEN** the user removes every name from a recorded file
- **THEN** each input takes its default, a variable no entry gives is not set, and answers are certain

## ADDED Requirements

### Requirement: Variables named like those of a job leave the reads of these names undecided
When `variables_named_like_job_variables` is in `not_known`, what reads a name that GitLab or the runner sets for every job SHALL be undecided, unless a variable of origin `pipeline` or `schedule`, or one of origin `project` for every environment, gives that name. `workflow:rules` SHALL still read null for a name in `CI_JOB`. A variable that refers to such a name SHALL NOT by itself leave a job undecided. Other names SHALL be decided as before.

#### Scenario: A rule on the job's name
- **WHEN** a job has the rule `if: $CI_JOB_NAME == "a"`
- **THEN** the job is undecided, and the message names `variables_named_like_job_variables`

#### Scenario: A variable that refers to one
- **WHEN** the configuration has the variable `CACHE: $CI_PROJECT_DIR/.cache` and no rule reads it
- **THEN** the pipeline is decided

#### Scenario: The project's variable is given
- **WHEN** the file has `{"key": "CI_JOB_NAME", "value": "p", "origin": "project"}`
- **THEN** a rule reads `p`, and is decided
