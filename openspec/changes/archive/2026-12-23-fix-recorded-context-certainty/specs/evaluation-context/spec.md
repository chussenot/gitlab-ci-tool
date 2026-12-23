## ADDED Requirements

### Requirement: The context says which facts it does not have
`not_known` (array, optional) SHALL name facts the file does not have: `inputs` and `environment_scoped_variables`. Another name, or `inputs` when the file has the field `inputs`, SHALL be a usage error. Without the field, or without a name in it, the file SHALL mean what it meant before: no input and no scoped variable but those it gives. The recorder of compatibility cases SHALL refuse the field.

#### Scenario: Another name
- **WHEN** the context has `"not_known": ["diffs"]`
- **THEN** the tool names `not_known[0]` and exits 3

#### Scenario: There are none
- **WHEN** the user removes both names from a recorded file
- **THEN** each input takes its default, a variable no entry gives is not set, and answers are certain

### Requirement: Inputs that are not known leave the configuration undecided
When `inputs` is in `not_known`, an entry file whose header declares an input, itself or through `spec:include`, SHALL NOT be loaded in `pipeline` mode: a `RUL007` SHALL say that the inputs are not given, and the result SHALL be incomplete. An entry file that declares none SHALL be read as before.

#### Scenario: A declared input
- **WHEN** the entry declares `env` with a default, and `inputs` is not known
- **THEN** `simulate` gives no pipeline and exits 2

#### Scenario: No declared input
- **WHEN** the entry has no `spec:inputs`
- **THEN** the answer is the one without `not_known`

### Requirement: Scoped variables that are not known leave the reads of a deployment job undecided
When `environment_scoped_variables` is in `not_known`, what a job with an environment reads by name in its rules SHALL be undecided, unless a variable of the origins `pipeline` or `schedule`, or of the release, gives that name. So SHALL be a reference between the variables of such a job. `workflow:rules`, includes, the environment's name and jobs without an environment SHALL be decided as before.

#### Scenario: A predefined name
- **WHEN** a job with `environment: prod` has the rule `if: $CI_COMMIT_BRANCH == "main"`
- **THEN** the job is undecided, and the message names `environment_scoped_variables`

#### Scenario: A job without an environment
- **WHEN** another job of that configuration has the same rule and no environment
- **THEN** the job is decided

#### Scenario: A pipeline variable
- **WHEN** the rule reads `$DEPLOY`, which an entry of origin `pipeline` gives
- **THEN** the job is decided: a scoped variable does not win over it
