# evaluation-context Specification

## Purpose

Defines the `--context` file: the server-side facts GitLab reads while composing a
configuration, given explicitly instead of read from the environment
([ADR-0005](../../../docs/explanation/decisions/0005-explicit-external-resolution.md)
decision 3; [research/rules-expressions-variables.md §4.4,
§5](../../../docs/explanation/research/rules-expressions-variables.md)). Slice 4 reads
the fields below; slice 5 adds fields for `simulate` under the same versioning rule.

## Requirements

### Requirement: The context file is versioned JSON
`--context FILE` SHALL read a JSON object whose `schema` is `gitlab-ci-tool/context/v1`. A file that does not parse, has another `schema`, or holds a field this spec does not define SHALL be a usage error naming the file and the field (exit 3). The engine SHALL read no environment variable; every fact comes from this file or from the profile's defaults.

#### Scenario: Unknown field
- **WHEN** the context file holds `"variabels": []`
- **THEN** the tool names the field `variabels` and exits 3 (golden `context-unknown-field`)

### Requirement: The context gives the configuration variables
`variables` (array, default empty) SHALL hold objects with `key` and `value` (strings), `masked` and `file` (booleans, default false; a file variable's value is the file's content), in increasing precedence, a later entry with the same key winning. They stand for GitLab's `config_variables`, the only variables include locations, `include:rules` and `expand_vars` see; YAML `variables:` never do.

#### Scenario: Variable used in a location
- **WHEN** the context gives `{"key": "DIR", "value": "ci"}` and the entry includes `$DIR/a.yml`
- **THEN** `ci/a.yml` is included (fixture `include-forms/variables-local`)

#### Scenario: A value GitLab cannot mask
- **WHEN** the context gives `{"key": "TOKEN", "value": "ab", "masked": true}`, or a masked value that is not `raw` with a character outside `[a-zA-Z0-9_+=/@:.~-]` (GitLab's `Ci::Maskable::REGEX`)
- **THEN** every command exits 3 with a usage error naming `TOKEN` and not its value

#### Scenario: A raw value GitLab masks
- **WHEN** the entry also has `"raw": true` and its value is `secreté1`: 8 characters or more, none a space, tab or line break (GitLab's `Ci::Maskable::MASK_AND_RAW_REGEX`)
- **THEN** the file is accepted and no output holds the value (fixture `include-forms/variables-masked-raw`, `TestMaskedRawValueWritten` in `internal/cli`)

#### Scenario: A raw value GitLab cannot mask
- **WHEN** a masked entry with `"raw": true` has the value `1234 5678`, or `sécret1` (7 characters)
- **THEN** every command exits 3 with a usage error naming the key and not its value

#### Scenario: YAML variables are not seen
- **WHEN** the entry defines `variables: {DIR: ci}` and includes `$DIR/a.yml` with no context
- **THEN** the location expands to `/a.yml` (fixture `include-forms/variables-file-variable-not-seen`)

### Requirement: The context gives pipeline inputs and the project
`inputs` (object, default empty) SHALL hold the pipeline inputs given to the entry's header in `pipeline` mode. `project` (object, optional) SHALL hold the analysed project's `full_path` and `sha`, used as `context_project` and `context_sha` in `includes` metadata.

#### Scenario: Context inputs
- **WHEN** the context gives `"inputs": {"env": "prod"}`
- **THEN** the entry's header receives `env` in `pipeline` mode (no recorded case: a case cannot give pipeline inputs; `TestContextInputs` in `internal/engine`)

### Requirement: The context gives the server name and changed paths
`server_fqdn` (string, default `gitlab.com`) SHALL be the host, with a non-default port and relative URL root, that component addresses must start with and that metadata URLs use. A `server_fqdn` the file gives SHALL also be the value of the variable `CI_SERVER_FQDN`, at a lower precedence than `variables`; the default SHALL NOT set it. `changed_paths` (array of strings or null, default null) SHALL be the pipeline's changed files, null meaning GitLab has no diff information.

#### Scenario: Server name for components
- **WHEN** the context gives `"server_fqdn": "gitlab.example.com"` and a component address starts with `gitlab.com/`
- **THEN** `lock` records a `component-error` outcome for the address, and `check` reports GitLab's message for it (fixture `include-forms/component-other-instance`)

#### Scenario: CI_SERVER_FQDN in a component address
- **WHEN** the context gives `"server_fqdn": "gitlab.com"`, does not set `CI_SERVER_FQDN`, and the entry includes the component `$CI_SERVER_FQDN/group/comp/build@1.2`
- **THEN** the locked `gitlab.com/group/comp/build@1.2` is included

### Requirement: Facts not given are GitLab's defaults and are reported
Without a context, the variable list and inputs SHALL be empty and changed paths unknown. A variable read by a location, a rule or `expand_vars` but not set SHALL be listed, once per run, in one `info` diagnostic of the extended view. The result SHALL stay complete: it is the result for the context given. When the context has a `pipeline`, a predefined variable whose value the context does not determine SHALL NOT be treated as unset: what reads it is undecided and the result is incomplete.

#### Scenario: Unset variables listed
- **WHEN** a configuration reads `$A` in a location and `$B` in an include rule, and no context is given
- **THEN** one `info` diagnostic lists `A` and `B`, and `check` does not exit 2 because of them

#### Scenario: Predefined variable not determined
- **WHEN** the context has a `pipeline` for a branch and an include rule reads `$CI_COMMIT_MESSAGE`, which no entry gives
- **THEN** the include is neither kept nor dropped, a diagnostic names `CI_COMMIT_MESSAGE`, and `check` exits 2 (golden `check-undecided-include`)

### Requirement: The pipeline object says which pipeline is simulated
`pipeline` (object, optional) SHALL hold `source` (string, required) and exactly one of `branch` (string), `tag` (string) or `merge_request` (object), and MAY hold `ref_protected` (boolean). `source` SHALL be one of `push`, `web`, `trigger`, `schedule`, `api`, `pipeline` and `merge_request_event`; `merge_request` SHALL be present exactly when `source` is `merge_request_event`. Any other source of the pin SHALL be a usage error saying that such pipelines are not simulated.

#### Scenario: Branch push
- **WHEN** the context gives `"pipeline": {"source": "push", "branch": "main"}`
- **THEN** a branch pipeline for `main` is simulated (golden `simulate-branch`)

#### Scenario: Two refs
- **WHEN** `pipeline` holds both `branch` and `tag`
- **THEN** the tool names both fields and exits 3 (golden `context-two-refs`)

#### Scenario: Child pipeline
- **WHEN** `source` is `parent_pipeline`
- **THEN** the tool says that pipelines of this source are not simulated and exits 3 (golden `context-source-not-simulated`)

### Requirement: Field names are matched with their case
Every field name of the context file SHALL be matched exactly as this spec writes it. A name that differs only in its case SHALL be a usage error naming the field, as any field this spec does not define.

#### Scenario: Capitalised name
- **WHEN** `pipeline` holds `"Source": "push"`
- **THEN** the tool names `pipeline.Source` and exits 3 (golden `context-name-case`)

### Requirement: A name is written once in an object
An object of the context file, at any depth, SHALL NOT repeat a name: not a field, a ref of `diffs` or a key within `inputs`. A repeat SHALL be a usage error naming it, with the same message in the tool and in the recorder. Two different objects MAY hold the same name.

#### Scenario: Two pipeline objects
- **WHEN** the file holds `"pipeline"` twice
- **THEN** the tool says that `pipeline` is repeated and exits 3, and the recorder refuses the case with the same words

### Requirement: A list of strings holds no null
`null` as an item of `changed_paths`, `existing_files`, `pipeline.merge_request.labels` or a list of `diffs` SHALL be a usage error naming the field and the item's index. It SHALL NOT be read as an empty string.

#### Scenario: Null path
- **WHEN** `changed_paths` is `[null]`
- **THEN** the tool names `changed_paths[0]` and exits 3 (golden `context-null-item`)

### Requirement: The source webide is refused
GitLab builds a Web IDE pipeline from the Web IDE's own terminal configuration, never from `.gitlab-ci.yml`. The source `webide` SHALL be a usage error that says so, in the tool and in the recorder.

#### Scenario: Web IDE pipeline
- **WHEN** `source` is `webide`
- **THEN** the tool says that such a pipeline does not come from `.gitlab-ci.yml` and exits 3 (golden `context-source-webide`)

### Requirement: The merge_request object gives the merge request's facts
`pipeline.merge_request` SHALL hold `iid` (integer), `source_branch` and `target_branch` (strings), all required, and MAY hold `event_type` (`detached` or `merged_result`), `title` (string), `draft` (boolean) and `labels` (array of strings). A fact not given SHALL be treated as not known, never as empty.

#### Scenario: Labels not given
- **WHEN** the merge request has no `labels` field and a rule reads `$CI_MERGE_REQUEST_LABELS`
- **THEN** the decision is undecided and names `CI_MERGE_REQUEST_LABELS` (golden `simulate-undecided-labels`)

#### Scenario: No labels
- **WHEN** `labels` is `[]` and a rule has `if: $CI_MERGE_REQUEST_LABELS`
- **THEN** the clause is false and the decision is made (fixture `rules/if-mr-no-labels`)

### Requirement: Several labels are not joined by the tool
`CI_MERGE_REQUEST_LABELS` SHALL be derived from `labels` only when it holds no label or one. GitLab joins several labels in the order of its database's collation, which the context does not give, so with two labels or more the variable SHALL be not known unless a `variables` entry gives its value.

#### Scenario: Several labels
- **WHEN** `labels` holds two labels or more and a rule reads `$CI_MERGE_REQUEST_LABELS`
- **THEN** the decision is undecided and names `CI_MERGE_REQUEST_LABELS`, unless a `variables` entry gives its value (golden `simulate-undecided-label-order`)

### Requirement: The project object gives the default branch and the cluster
`project` SHALL also accept `default_branch` (string), the value of `CI_DEFAULT_BRANCH`, and `kubernetes_active` (boolean), the fact `only:kubernetes` reads. Both are optional.

#### Scenario: Default branch
- **WHEN** `default_branch` and the pipeline's branch are both `main` and a rule has `if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH`
- **THEN** the clause is true (fixture `rules/if-default-branch`)

### Requirement: changed_paths is given, known not to exist, or not known
With a `pipeline`, an array SHALL be the pipeline's changed files and `null` SHALL mean that GitLab has no diff, as for a new branch. An absent field SHALL mean "no diff" for a tag and for every source but `push` and `merge_request_event`, and "not known" otherwise. An array for a pipeline that cannot have a diff, and `null` for a merge request, which always has one, SHALL be usage errors.

#### Scenario: Changed files not given
- **WHEN** a push to a branch is simulated, the context has no `changed_paths`, and a rule has `changes: [src/**/*]`
- **THEN** the decision is undecided and names `changed_paths` (golden `simulate-undecided-changes`)

#### Scenario: New branch
- **WHEN** `changed_paths` is `null`
- **THEN** `changes: [src/**/*]` is true (fixture `rules/changes-new-branch`)

#### Scenario: Scheduled pipeline
- **WHEN** the source is `schedule` and the context has no `changed_paths`
- **THEN** `changes: [src/**/*]` is true (fixture `rules/changes-schedule`)

#### Scenario: Changed files of a tag
- **WHEN** `pipeline.tag` is set and `changed_paths` is an array
- **THEN** the tool names `changed_paths` and exits 3 (golden `context-tag-with-diff`)

#### Scenario: Pipeline of another pipeline
- **WHEN** the source is `pipeline` and the context has no `changed_paths`
- **THEN** every `changes` is true (fixture `rules/changes-source-pipeline`; one `rules/changes-source-<source>` per source)

#### Scenario: Merge request without a diff
- **WHEN** the source is `merge_request_event` and `changed_paths` is `null`
- **THEN** the tool names `changed_paths` and exits 3

### Requirement: diffs gives the changes against other refs
`diffs` (object, optional) SHALL map a ref, as `compare_to` writes it after expansion (`develop` and `refs/heads/develop` are two keys), to the files changed since the merge base with it, or `null` when it does not resolve. A ref not listed SHALL be not known. `null` SHALL be a usage error for `HEAD`, a given `project.default_branch`, the pipeline's branch or tag, and `refs/merge-requests/<iid>/head`.

#### Scenario: Unresolved ref
- **WHEN** `diffs` is `{"nope": null}` and a job rule has `changes: {paths: [a], compare_to: nope}`
- **THEN** the rule fails with `rules:changes:compare_to is not a valid ref` (fixture `simulate/parse-failure-alone`)

#### Scenario: One branch, two names
- **WHEN** `diffs` lists `develop` only and a job has `compare_to: refs/heads/develop`
- **THEN** the job is undecided, and is decided once `diffs` lists `refs/heads/develop` too (fixture `rules/compare-to-match`)

#### Scenario: A default branch that does not resolve
- **WHEN** `project.default_branch` is `trunk` and `diffs` is `{"trunk": null}`
- **THEN** the tool names `diffs.trunk` and exits 3, and the recorder refuses the case too (row `a default branch that does not resolve` of `internal/evalctx/testdata/contexts.json`)

#### Scenario: The pipeline's branch
- **WHEN** `pipeline.branch` is `feature` and `diffs` is `{"feature": null}`
- **THEN** the tool names `diffs.feature` and exits 3, and the recorder refuses the case too

#### Scenario: No default branch given
- **WHEN** the context has no `project.default_branch`, the branch is `feature` and `diffs` is `{"main": null}`
- **THEN** the context is read, though the recorder, which assumes `main`, cannot record it

#### Scenario: A merge request's branch that is gone
- **WHEN** `diffs` is `null` for a merge request's source or target branch, not the default one
- **THEN** the context is read and the ref does not resolve, though the recorder cannot record it

### Requirement: Existing files default to the working tree
`existing_files` (array of strings, optional) SHALL be the repository's files at the pipeline's commit, for `exists`. Without it, the files under the root SHALL be used, as for `include:rules`.

#### Scenario: Files given
- **WHEN** `existing_files` is `["Dockerfile"]`, the working tree has none, and a rule has `exists: [Dockerfile]`
- **THEN** the clause is true (golden `simulate-existing-files`)

### Requirement: A variable entry names its origin
A `variables` entry MAY hold `origin`: `predefined`, `instance`, `group`, `project`, `pipeline` or `schedule`. Without it the entry SHALL be `predefined` when its key is in the table of predefined names (`variables` spec) and `project` otherwise. `origin: predefined` with a key outside the table SHALL be a usage error. A `predefined` entry MAY have the `value` `null`: GitLab does not set the variable in this pipeline.

#### Scenario: Saying that a variable is not set
- **WHEN** the context gives `{"key": "CI_OPEN_MERGE_REQUESTS", "value": null}` and a rule has `if: $CI_OPEN_MERGE_REQUESTS`
- **THEN** the clause is false and the decision is made (golden `simulate-null-predefined`)

#### Scenario: Misspelt predefined name
- **WHEN** an entry has `"key": "CI_COMIT_BRANCH", "origin": "predefined"`
- **THEN** the tool names the key and exits 3 (golden `context-unknown-predefined`)

### Requirement: The trigger API's own variables are given or not known
GitLab adds the pipeline variable `TRIGGER_PAYLOAD` to every pipeline of the trigger API, and `TRIGGER_REQUEST_BODY` behind a feature flag. For the sources `trigger` and `pipeline`, each SHALL be not known unless an entry of origin `pipeline`, their default origin there, gives it. The value `null` SHALL say that it is not set, except for `TRIGGER_PAYLOAD` with the source `trigger`, a usage error. For any other source they are ordinary names.

#### Scenario: Payload not given
- **WHEN** the source is `trigger` and an include rule has `if: $TRIGGER_PAYLOAD`
- **THEN** the include is neither kept nor dropped and `check` exits 2 (golden `check-trigger-payload`)

#### Scenario: Created by a trigger job
- **WHEN** the source is `pipeline` and an entry gives `TRIGGER_PAYLOAD` the value `null`
- **THEN** a rule `if: $TRIGGER_PAYLOAD` is false (fixture `variables/trigger-payload-not-set`)

### Requirement: Origins agree with the source
An entry of origin `schedule` SHALL be a usage error unless the source is `schedule`, and one of origin `pipeline` SHALL be one when it is: GitLab gives a scheduled pipeline the schedule's variables only.

#### Scenario: Schedule variable in a push
- **WHEN** the source is `push` and an entry has `"origin": "schedule"`
- **THEN** the tool names the entry's key and exits 3

### Requirement: Pipeline variables GitLab refuses are reported
GitLab creates no pipeline when two pipeline variables have the same key as written, or a key is blank, longer than 255 characters or not made of letters, digits and `_` once stripped. `check` SHALL then report the result as not checked, with GitLab's error, and SHALL NOT call the file a usage error or the configuration valid. `--mode lint` has no pipeline variables, so it SHALL NOT report them.

#### Scenario: Invalid key
- **WHEN** an entry of origin `pipeline` has the key `MY-VAR`
- **THEN** `check` exits 2 with GitLab's message (golden `check-invalid-variable-key`, fixture `simulate/variables-invalid-key`)

#### Scenario: Repeated key
- **WHEN** two entries of origin `pipeline` have the key `A`
- **THEN** `check` exits 2 with `Duplicate variable name: A` (golden `check-repeated-variable-key`, fixture `simulate/variables-repeated-key`)

#### Scenario: Repeated key with markup
- **WHEN** two entries of origin `pipeline` have the key `a<b>&`
- **THEN** `check` quotes `Duplicate variable name: a&amp;`, as `simulate` shows it (goldens `check-repeated-key-markup`, `simulate-repeated-key-markup`)
- **AND** for a key whose sanitized text the tool does not reproduce, `check` says that GitLab shows it sanitized (golden `check-repeated-key-element`)

### Requirement: simulate reports refused variables as an error
When GitLab refuses the pipeline variables, `simulate` SHALL give GitLab's error as a certain error (`RUL009`), the only one of the GitLab view, because GitLab does not read the configuration. It SHALL NOT report the refusal as not checked.

#### Scenario: Invalid key in simulate
- **WHEN** an entry of origin `pipeline` has the key `MY-VAR`
- **THEN** the outcome is `config_error`, `RUL009` holds GitLab's message, and `simulate` exits 1 (golden `simulate-refused-variables-json`)

### Requirement: The draft state agrees with the title
GitLab reads `draft` from the title. When the merge request gives both, they SHALL agree, or the file is a usage error.

#### Scenario: Draft title
- **WHEN** `title` is `Draft: x` and `draft` is false
- **THEN** the tool names `pipeline.merge_request.draft` and exits 3

### Requirement: A variable entry says when it applies
An entry MAY hold `raw` (boolean, default false), `protected` (boolean, default false) and `environment_scope` (string, default `*`). `protected` SHALL be accepted for the origins `instance`, `group` and `project`, `environment_scope` for `group` and `project`; for another origin they SHALL be a usage error.

#### Scenario: Scope on a pipeline variable
- **WHEN** an entry has `"origin": "pipeline", "environment_scope": "prod"`
- **THEN** the tool names the entry's key and `environment_scope`, and exits 3 (golden `context-scope-origin`)

### Requirement: A predefined entry that contradicts the context is an error
An entry for a predefined variable the tool derives from another field SHALL be accepted when both agree, and otherwise SHALL be a usage error naming the key and the field. An entry for `CI_PIPELINE_NAME` or `CI_PIPELINE_CREATED_AT` SHALL be accepted and ignored, whatever its value (`variables` spec).

#### Scenario: Contradiction
- **WHEN** `pipeline.branch` is `main` and an entry sets `CI_COMMIT_BRANCH` to `dev`
- **THEN** the tool names `CI_COMMIT_BRANCH` and `pipeline.branch` and exits 3 (golden `context-contradiction`)

#### Scenario: Name of the pipeline
- **WHEN** a predefined entry gives `CI_PIPELINE_NAME` the value `abc`
- **THEN** the file is accepted and rules read null (fixture `variables/pipeline-name-given`)

### Requirement: The same context serves every command
With a `pipeline`, the derived variables SHALL also be seen by include locations, `include:rules` and `expand_vars`, in every command, so `simulate` composes the configuration `check` composes with the same file. In `--mode lint`, `pipeline` SHALL NOT change the result.

#### Scenario: include:rules and job rules agree
- **WHEN** the context simulates a tag and both an include and a job have `rules: [{if: $CI_COMMIT_TAG}]`
- **THEN** the file is included and the job is created (fixture `simulate/include-and-job-rules`)

### Requirement: An entry with only a key is a variable that is not known
An entry of `variables` with a `key` and no other field SHALL say that the variable may be set and that its value is not known. What reads it, its presence included, SHALL be undecided, whatever another entry or field says of that name. An entry without a `value` that has another field SHALL be a usage error. The recorder of compatibility cases SHALL refuse the entry.

#### Scenario: A rule reads it
- **WHEN** the context has `{"key": "DEPLOY"}` and a job has the rule `if: $DEPLOY`
- **THEN** the job is undecided, the message names `DEPLOY`, and the exit code is 2

#### Scenario: Another field
- **WHEN** an entry is `{"key": "DEPLOY", "origin": "project"}`
- **THEN** the tool asks for a string key and value and exits 3

### Requirement: The context says which facts it does not have
`not_known` (array, optional) SHALL name facts the file does not have: `inputs`, `environment_scoped_variables`, `variables_named_like_job_variables`, `pipeline_source` and `pipeline_ref`. Another name, or the name of a fact the file has (`inputs`, the pipeline's source, its ref), SHALL be a usage error. Without the field, or without a name in it, the file SHALL mean what it meant before. The recorder of compatibility cases SHALL refuse the field.

#### Scenario: Another name
- **WHEN** the context has `"not_known": ["diffs"]`
- **THEN** the tool names `not_known[0]` and exits 3

#### Scenario: There are none
- **WHEN** the user removes every name from a recorded file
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

### Requirement: A source or a ref that is not known leaves its reads undecided
With `pipeline_source` in `not_known`, `pipeline` SHALL need no `source`; with `pipeline_ref`, no `branch`, `tag` or `merge_request`. What reads the missing fact, in `only`, `except`, a variable derived from it or an include, SHALL be undecided. A source that matches a value of `only:refs` SHALL decide it without the ref, and a merge request pipeline SHALL match no branch and no tag.

#### Scenario: A branch name
- **WHEN** the source is `push`, the ref is not known, and jobs have `only: [main]` and `only: [pushes]`
- **THEN** the first is undecided, the message names `pipeline_ref`, and the second is created

#### Scenario: The source is given too
- **WHEN** the file has `pipeline.source` and `pipeline_source` in `not_known`
- **THEN** the tool names `not_known[0]` and exits 3
