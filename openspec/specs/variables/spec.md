# variables Specification

## Purpose

Defines which value a variable has when a rule reads it: where variables come from, which one
wins, and how references between them are expanded (`lib/gitlab/ci/variables/builder.rb`,
`builder/*.rb`, `collection.rb`, `collection/sort.rb`, `lib/expand_variables.rb`).

## Requirements

### Requirement: Precedence follows GitLab's builder
When a job's rules are evaluated, a variable defined by several sources SHALL have the value of the last of: predefined variables; the variables of the configuration; the user variables (`GITLAB_USER_*`); instance; group; project; pipeline; schedule; release variables (`CI_RELEASE_*`). Within one source, a later entry SHALL win. Among the configuration's variables, the matching rule's SHALL win over the job's, and the job's over the root's.

#### Scenario: Project over job
- **WHEN** a job sets `A: job` and the context gives `A` as `project` with the value `server`
- **THEN** rules read `server` (fixture `variables/project-over-job`)

#### Scenario: Order in the file does not matter across origins
- **WHEN** the context lists `A` as `pipeline`, then `A` as `group`
- **THEN** rules read the `pipeline` value (fixture `variables/pipeline-over-group`)

#### Scenario: Configuration over predefined
- **WHEN** the root sets `CI_COMMIT_BRANCH: other` and `main` is pushed
- **THEN** a job rule reads `other` (fixture `variables/yaml-over-predefined`)

### Requirement: Jobs inherit root variables as inherit says
Root variables, workflow rule variables included, SHALL reach a job unless `inherit:variables` is false; a list SHALL keep only the names listed.

#### Scenario: Not inherited
- **WHEN** the root sets `A`, a job has `inherit: {variables: false}` and `rules: [{if: $A}]`
- **THEN** the job is not created (fixture `variables/inherit-false`)

### Requirement: Protected and scoped variables apply where GitLab applies them
A `protected` variable SHALL exist only when the ref is protected; when `ref_protected` is not given, reading one SHALL be undecided. A variable with an `environment_scope` SHALL reach a job only when the scope matches the job's expanded environment name: `*`, the exact name, or a `*` pattern; among matches of one origin the most specific SHALL win. Without an environment, only the scope `*` applies.

#### Scenario: Protected variable on an unprotected ref
- **WHEN** `ref_protected` is false and a rule reads a protected `TOKEN_SET`
- **THEN** the variable is null (fixture `variables/protected-unprotected-ref`)

#### Scenario: Protection not given
- **WHEN** `ref_protected` is absent
- **THEN** the job is undecided and the record names `pipeline.ref_protected` (golden `simulate-undecided-protected`)

#### Scenario: Scoped variable
- **WHEN** `URL` has the scope `prod/*` and a job has `environment: prod/eu`
- **THEN** the job's rules see `URL`, and a job without an environment does not (fixture `variables/environment-scope`)

### Requirement: The predefined names of the pin are in a table
The tool SHALL hold a table, per pin, of every predefined name GitLab can set while a pipeline is created: when it is set, how its value follows from the context, if it does, and the Ruby line that says so.

#### Scenario: Row without a source
- **WHEN** a row of the table names no Ruby file and line
- **THEN** a test fails

### Requirement: The context determines predefined variables
With a `pipeline`, the tool SHALL set every predefined variable the context determines, among them `CI_PIPELINE_SOURCE`, `CI_COMMIT_REF_NAME`, `CI_COMMIT_BRANCH`, `CI_COMMIT_TAG`, `CI_DEFAULT_BRANCH`, `CI_COMMIT_SHA`, the `CI_PROJECT_*` names and slugs and the `CI_MERGE_REQUEST_*` facts given; and for a job `CI_JOB_NAME`, `CI_JOB_STAGE`, `CI_NODE_INDEX`, `CI_NODE_TOTAL` and `CI_ENVIRONMENT_NAME`.

#### Scenario: Merge request pipeline
- **WHEN** a merge request from `feature` is simulated
- **THEN** `CI_COMMIT_REF_NAME` is `feature`, `CI_MERGE_REQUEST_SOURCE_BRANCH_NAME` is `feature` and `CI_COMMIT_BRANCH` is null (fixture `variables/predefined-merge-request`)

#### Scenario: Tag pipeline
- **WHEN** the tag `v1` is simulated
- **THEN** `CI_COMMIT_TAG` is `v1` and `CI_COMMIT_BRANCH` is null (fixture `variables/predefined-tag`)

### Requirement: A name read has one of four states
A variable a rule reads SHALL be: set; null because GitLab does not set this predefined name in such a pipeline; undecided because the name is predefined and the context does not determine it; or null because nothing sets it. Only the third SHALL make the decision undecided. Names in the fourth state SHALL be listed by the `info` diagnostic for unset variables.

#### Scenario: Unknown project variable
- **WHEN** a rule has `if: $DEPLOY_ENABLED` and nothing sets it
- **THEN** the clause is false, the result is complete, and the `info` diagnostic lists `DEPLOY_ENABLED` (golden `simulate-unset-listed`)

#### Scenario: Undetermined predefined variable
- **WHEN** a branch is pushed and a rule reads `$CI_COMMIT_MESSAGE`, which no entry gives
- **THEN** the job is undecided, and the diagnostic says to give `CI_COMMIT_MESSAGE` in `variables`, `null` if it is not set (golden `simulate-undecided-reached`)

### Requirement: Variables of the trigger API are undecided unless given
In a pipeline of source `trigger` or `pipeline`, `TRIGGER_PAYLOAD` and `TRIGGER_REQUEST_BODY` SHALL be undecided in include rules, `workflow:rules` and job rules unless a `variables` entry of origin `pipeline` gives them; an entry of a lower origin SHALL NOT decide them, since the pipeline's variable would win. With any other source they are null when nothing sets them.

#### Scenario: Presence of the payload
- **WHEN** the source is `trigger` and a job rule has `if: $TRIGGER_PAYLOAD == null`
- **THEN** the job is undecided and the record names `TRIGGER_PAYLOAD` (GitLab does not create it: fixture `variables/trigger-payload`)

#### Scenario: Another source
- **WHEN** the source is `push` and a job rule has `if: $TRIGGER_PAYLOAD`
- **THEN** the clause is false (fixture `variables/trigger-payload-push`)

### Requirement: workflow:rules do not see the trigger's token
In a pipeline of source `trigger`, `CI_TRIGGER_SHORT_TOKEN` SHALL be null in `workflow:rules`, even when an entry gives it, and undecided in job rules unless an entry gives it. `CI_PIPELINE_TRIGGERED` SHALL be `true` in both.

#### Scenario: Token in both kinds of rule
- **WHEN** the source is `trigger` and a workflow rule and a job rule have `if: $CI_TRIGGER_SHORT_TOKEN`
- **THEN** the workflow rule does not match, and GitLab creates the job (fixture `workflow-rules/trigger`)

### Requirement: Runtime facts are undecided unless given
`CI_PIPELINE_IID` read by a job rule, and `CI_PAGES_DOMAIN`, `CI_PAGES_HOSTNAME` and `CI_PROJECT_REPOSITORY_LANGUAGES` read by any rule, SHALL be undecided unless a `variables` entry gives them: no other field of the context determines them.

#### Scenario: Pipeline IID in a job rule
- **WHEN** a job rule has `if: $CI_PIPELINE_IID` and no entry gives it
- **THEN** the job is undecided and the diagnostic names `CI_PIPELINE_IID` (golden `simulate-undecided-iid`; a dry run reads it as empty, a created pipeline does not)

#### Scenario: Pages domain given
- **WHEN** an entry gives `CI_PAGES_DOMAIN` the value `pages.example.com` and a rule has `if: $CI_PAGES_DOMAIN`
- **THEN** the clause is true and the decision is made (golden `simulate-pages-domain-given`)

### Requirement: References are expanded in dependency order
Where GitLab reads expanded values (`changes` and `exists` patterns, `compare_to`, environment names), references between variables SHALL be expanded in the order of their dependencies. A raw variable, or one with `expand: false`, SHALL NOT be expanded and SHALL be inserted as it is; `$$` SHALL be kept; an unset name SHALL become empty; a file variable SHALL give its content.

#### Scenario: Chain
- **WHEN** a job has `A: "$B/x"`, `B: "$C"`, `C: src` and `changes: ['$A']`, and `src/x` changed
- **THEN** the clause is true (fixture `variables/expand-chain`)

#### Scenario: Raw variable
- **WHEN** `A` is `{value: "$B", expand: false}` and a pattern is `$A/x`
- **THEN** the pattern is `$B/x` with a literal `$B` (fixture `variables/expand-raw`)

### Requirement: Lazy variables are taken as written
A lazy variable is a predefined variable GitLab appends as a `LazyItem`: the names set by `append_variable` in `builder/pipeline.rb`, among them `CI_COMMIT_TAG`, `CI_COMMIT_MESSAGE` and `CI_OPEN_MERGE_REQUESTS`. A reference in its value SHALL NOT be expanded and SHALL NOT take part in a cycle; the value SHALL be inserted as it is where another variable refers to it. An entry of the same name with another origin SHALL be an ordinary variable.

#### Scenario: Tag that holds a reference
- **WHEN** the tag is `v$Z`, a job has `A: "$CI_COMMIT_TAG"` and `exists: ["d/$A.txt"]`, and the file `d/v$Z.txt` exists
- **THEN** the clause is true (fixture `variables/lazy-tag-through-variable`)

#### Scenario: No cycle through a lazy variable
- **WHEN** the tag is `v$A` and a job has `A: "$CI_COMMIT_TAG"`
- **THEN** the job is created (fixture `variables/lazy-tag-no-cycle`)

### Requirement: The pipeline has no name while rules are evaluated
`CI_PIPELINE_NAME` and `CI_PIPELINE_CREATED_AT` SHALL be null in includes, `workflow:rules` and job rules, whatever `workflow:name` is and whatever a predefined entry gives; the entry SHALL be accepted. A variable of that name from the configuration, or from an entry of another origin, SHALL be read with the precedence of its source.

#### Scenario: Named pipeline
- **WHEN** `workflow:name` is `abc` and a job has `rules: [{if: '$CI_PIPELINE_NAME == null'}]`
- **THEN** the job is created (fixture `variables/pipeline-name-null`)

#### Scenario: Name given by a predefined entry
- **WHEN** a predefined entry gives `CI_PIPELINE_NAME` the value `abc`
- **THEN** the entry is accepted and rules read null (fixture `variables/pipeline-name-given`)

#### Scenario: Project variable of that name
- **WHEN** the context gives `CI_PIPELINE_NAME` as `project` with the value `mine`
- **THEN** rules read `mine` (fixture `variables/pipeline-name-project-variable`; for a job variable, `variables/pipeline-name-job-variable`)

### Requirement: Expansion errors are GitLab's
A cycle of two or more variables SHALL fail a created job with `<job>: circular variable reference detected: ["A", "B"]`, and expanded values beyond 10 MiB with GitLab's limit message. The references of every variable that is neither raw nor lazy SHALL count for that limit, whether another variable refers to it or not. A variable referring to itself SHALL NOT be a cycle.

#### Scenario: Cycle
- **WHEN** a created job has `variables: {A: "$B", B: "$A"}`
- **THEN** the outcome is `config_error` with GitLab's message (fixture `variables/cycle`)

#### Scenario: Size limit
- **WHEN** the expanded values of a created job exceed the limit at `D`
- **THEN** the message is ``<job>: expanded variables exceed the limit of 10 MiB at variable `D` `` (fixture `variables/expand-size-limit`)

#### Scenario: Cycle in a job not created
- **WHEN** the same job is dropped by its rules
- **THEN** no error is reported (fixture `variables/cycle-job-dropped`)

### Requirement: The names in an expansion error are GitLab's or withheld
The names in an expansion error SHALL be those GitLab gives, in its order, which follows the order of its variables. When a variable that may not exist, or a text that is not given, could change them, the outcome and the exit code SHALL be kept, the names and `message` withheld, and a diagnostic SHALL name each such variable and the circle.

#### Scenario: Order of the names
- **WHEN** the branch is `b$A`, a created job has `variables: {A: "$CI_COMMIT_REF_NAME"}` and the context gives the project's texts
- **THEN** the message names `["A", "CI_COMMIT_REF_NAME"]` (fixture `variables/cycle-branch-name`)

#### Scenario: Project text that refers into the circle
- **WHEN** the context gives the project's texts, the description is `see $B`, and a created job has `variables: {A: "$B", B: "$A"}`
- **THEN** the message names `["B", "A"]` (fixture `variables/cycle-order-project-description`)

#### Scenario: Project text not given
- **WHEN** the context does not give the project's texts and a created job has that circle
- **THEN** the outcome is `config_error` with exit 1, `message` is null, the error has no names, and `RUL007` names each text (golden `simulate-cycle`)

### Requirement: A variable read names the source that won and those it shadowed
Every variable in a decision record SHALL give its value, the source it came from (the context field or entry, or the position in the configuration), and the sources it shadowed, in order of precedence.

#### Scenario: Shadowed definitions
- **WHEN** `A` is set by the root, by the job, and in the context as `project`
- **THEN** the record names the context entry as the source, and the job's and the root's positions as shadowed (golden `simulate-shadowed-variable`)

### Requirement: A blank environment name sets no environment variables
When the expanded name of a job's environment is empty or holds only ASCII white space, `CI_ENVIRONMENT_NAME` and the variables beside it SHALL NOT be set in the job's rules. A name that holds a null byte is a crash of GitLab (`simulation` spec).

#### Scenario: Name that expands to a space
- **WHEN** a job has `environment: $E` and `E` is one space
- **THEN** `$CI_ENVIRONMENT_NAME == null` is true (fixture `variables/environment-expands-to-space`)

#### Scenario: Name that expands to a no-break space
- **WHEN** a job has `environment: $E` and `E` is one no-break space
- **THEN** `$CI_ENVIRONMENT_NAME != null` is true (fixture `variables/environment-expands-to-nbsp`)
