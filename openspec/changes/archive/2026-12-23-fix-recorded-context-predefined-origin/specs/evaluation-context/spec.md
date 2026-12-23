## MODIFIED Requirements

### Requirement: Variables named like those of a job leave the reads of these names undecided
When `variables_named_like_job_variables` is in `not_known`, these names SHALL be undecided where they are read: one set for every job; a predefined one that only an entry without `origin` gives; one the configuration sets too, unless an entry says that it is GitLab's or null. An entry of origin `pipeline` or `schedule`, or `project` for every environment, SHALL settle a name. `workflow:rules` SHALL read null for `CI_JOB*`. A reference to such a name SHALL NOT alone leave a job undecided.

#### Scenario: A rule on the job's name
- **WHEN** a job has the rule `if: $CI_JOB_NAME == "a"`
- **THEN** the job is undecided, and the message names `variables_named_like_job_variables`

#### Scenario: A variable that refers to one
- **WHEN** the configuration has the variable `CACHE: $CI_PROJECT_DIR/.cache` and no rule reads it
- **THEN** the pipeline is decided

#### Scenario: The project's variable is given
- **WHEN** the file has `{"key": "CI_JOB_NAME", "value": "p", "origin": "project"}`
- **THEN** a rule reads `p`, and is decided

#### Scenario: An entry without its origin
- **WHEN** the file has `{"key": "CI_PROJECT_ID", "value": "1"}` and a rule reads `$CI_PROJECT_ID`
- **THEN** the job is undecided; with `"origin": "predefined"` in the entry it is decided

#### Scenario: A name the configuration sets
- **WHEN** the file has `project.default_branch`, the configuration sets `CI_DEFAULT_BRANCH`, and a rule reads it
- **THEN** the job is undecided; when the configuration does not set it, it is decided
