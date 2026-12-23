# simulation Specification

## Purpose

Defines `simulate`: the plan of the pipeline GitLab would create for one configuration and one
context, and why. It follows the creation chain at the pin
(`lib/gitlab/ci/pipeline/chain/{evaluate_workflow_rules,seed,populate}.rb`,
`lib/gitlab/ci/pipeline/seed/{pipeline,stage,build}.rb`).

## Requirements

### Requirement: simulate needs a pipeline context
`simulate [FILE] --context FILE` SHALL compose the configuration as `check` does in pipeline mode and simulate the pipeline the context describes. A missing `--context`, a context without `pipeline`, or `--mode lint` SHALL be a usage error (exit 3).

#### Scenario: No pipeline in the context
- **WHEN** the context file holds only `variables`
- **THEN** the tool says that `simulate` needs `pipeline` and exits 3 (golden `simulate-no-pipeline`)

### Requirement: Only a complete, valid configuration is simulated
If GitLab would reject the configuration, `simulate` SHALL report the diagnostics as `check` does, make no decision, and exit 1. If the configuration could not be fully analysed, it SHALL report what was not checked, make no decision, and exit 2.

#### Scenario: Invalid configuration
- **WHEN** a job names a stage that does not exist
- **THEN** `simulate` prints the diagnostics of `check`, `pipeline.outcome` is `config_error`, `jobs` is `null`, and it exits 1 (golden `simulate-invalid`)

### Requirement: Rules that leave out every include give an empty pipeline
When the only error of a configuration is that it has no visible job, and `include:rules` left out an include, `simulate` SHALL give the outcome `filtered_by_rules` with GitLab's message and exit 0, as GitLab does when it creates the pipeline; `check` SHALL still report the error, which `simulate` SHALL give as an `info`. With another error or something not checked, this rule SHALL NOT apply.

#### Scenario: The only include is left out
- **WHEN** the configuration is `include: [{local: a.yml, rules: [{when: never}]}]`
- **THEN** the outcome is `filtered_by_rules` and `simulate` exits 0 (fixture `simulate/include-left-out`; with a rule on the branch that does not match, `simulate/include-left-out-branch`; golden `simulate-include-left-out-json`)

#### Scenario: Something else is not checked
- **WHEN** the only include is left out and a `workflow:rules` expression is not checked
- **THEN** the outcome is `undecided`, the error about the visible job is not certain, and `simulate` exits 2 (golden `simulate-include-left-out-unchecked-json`)

### Requirement: The pipeline has one outcome
The output SHALL give one outcome: `created`; `filtered_by_workflow_rules` or `filtered_by_rules`, GitLab's failure reasons, which a recording holds as a value, with GitLab's message; `config_error`, with GitLab's messages; `crash`; or `undecided`. While any job is undecided the outcome SHALL be `undecided`, unless a decided job makes it `config_error` or `crash` whatever the others do.

#### Scenario: Created
- **WHEN** at least one job outside `.pre` and `.post` is created, not already failed, and there is no error
- **THEN** the outcome is `created` (fixture `simulate/created`)

#### Scenario: Only .pre and .post jobs left
- **WHEN** rules drop every job except one in `.pre`
- **THEN** the outcome is `filtered_by_rules` with `The resulting pipeline would have been empty. Review the rules configuration.` (fixture `simulate/only-pre-post`)

### Requirement: Jobs created already failed do not make a pipeline
A job GitLab creates already failed (`failure_reason`) SHALL NOT count when GitLab decides that a pipeline is empty, like a job of `.pre` or `.post`. A pipeline that would hold only such jobs SHALL have the outcome `filtered_by_rules`, with GitLab's message.

#### Scenario: Only a failed job
- **WHEN** the only job has a rule GitLab cannot evaluate
- **THEN** the outcome is `filtered_by_rules` and `simulate` exits 0 (fixture `simulate/only-failed-job`)

#### Scenario: A failed job and a job of .pre
- **WHEN** the pipeline would hold that job and a job of `.pre`
- **THEN** the outcome is `filtered_by_rules` (fixture `simulate/only-failed-job-and-pre`)

### Requirement: message is the text GitLab stores and errors are its parts
`pipeline.errors` SHALL hold each error as GitLab words it. For a `config_error`, `pipeline.message` SHALL be the text GitLab stores for the pipeline: the errors joined by a line break and passed through its HTML sanitizer, which writes `&`, `<` and `>` as `&amp;`, `&lt;` and `&gt;`, removes U+FFFE and U+FFFF, reads character references, and drops tags, keeping what they hold.

#### Scenario: Characters of HTML
- **WHEN** the job `a & b <> c` needs a job that is not created
- **THEN** `message` names the job as `a &amp; b &lt;&gt; c`, and `errors` as `a & b <> c` (fixture `simulate/error-escaped`)

#### Scenario: Characters the sanitizer removes
- **WHEN** the name of that job holds U+FFFE and U+FFFF
- **THEN** `message` holds the name without them (fixture `simulate/error-noncharacter`)

#### Scenario: Tags the sanitizer drops
- **WHEN** the context repeats the pipeline variable key `a<b>&`
- **THEN** `message` is `Duplicate variable name: a&amp;` (fixture `simulate/variables-repeated-key-html`)

#### Scenario: Character references
- **WHEN** the names of such jobs hold `a&amp;b`, `x&#60;y` and `a&b;c`
- **THEN** `message` holds `a&amp;b`, `x&lt;y` and `a&amp;b;c` (fixture `simulate/error-markup-references`)

#### Scenario: Any tag without attributes
- **WHEN** the names of such jobs hold `x<B>y`, `deploy <env>` and `<<b>b>`
- **THEN** `message` holds `xy`, `deploy ` and `&lt;b&gt;` (fixture `simulate/error-markup-tags`)

### Requirement: message is null when GitLab's text is not known
`pipeline.message` SHALL be null when an error is certain but the whole text is not known: a job is undecided or something was not checked, so that GitLab could report more errors, the names in an error are withheld, or an error holds markup the tool does not reproduce (a tag with an attribute, a comment, an entity such as `&copy;`). The outcome, the listed `errors` and the exit code SHALL stay those of the certain errors.

#### Scenario: Certain error beside an undecided job
- **WHEN** a created job needs a job that is not created, and another job is undecided
- **THEN** the outcome is `config_error`, `errors` holds the missing need, `message` is null, and `simulate` exits 1 (golden `simulate-errors-beside-undecided-json`)

#### Scenario: Job name that looks like a tag
- **WHEN** the job `a<s x>c` needs a job that is not created
- **THEN** `errors` holds the raw text, `message` is null, and `simulate` exits 1 (golden `simulate-error-with-markup-json`)

#### Scenario: Tag with an attribute
- **WHEN** the name of a job that needs a missing job holds `a<b c>d`
- **THEN** the outcome is `config_error` and `message` is null (recorded in `simulate/error-markup-attribute`)

### Requirement: An unknown text that could close a circle is undecided
When a variable of a created job refers to a text the context does not give, and GitLab follows the references in that text, the outcome SHALL be `undecided` and the diagnostic SHALL name the text. A lazy variable (a predefined variable whose text GitLab takes as written, such as `CI_COMMIT_MESSAGE`; `variables` spec), or a predefined one whose value cannot hold a reference (a number, a slug, a host, the name of the project), SHALL NOT make the outcome undecided for that reason.

#### Scenario: Description
- **WHEN** a created job has `variables: {A: $CI_PROJECT_DESCRIPTION}` and the context does not give the description
- **THEN** the outcome is `undecided` and the diagnostic names `CI_PROJECT_DESCRIPTION`

#### Scenario: Commit message
- **WHEN** a created job has `variables: {A: $CI_COMMIT_MESSAGE}` and the context does not give the message
- **THEN** the outcome is `created`

#### Scenario: Number
- **WHEN** a created job has `variables: {A: $CI_PIPELINE_IID-$CI_PROJECT_ID}` and the context gives neither
- **THEN** the outcome is `created` (no recorded case: what is unknown is the tool's own state; `TestRun` in `internal/simulate`)

#### Scenario: Name of the project
- **WHEN** a created job has `variables: {A: $CI_PROJECT_TITLE}` and the context does not give the title, in which GitLab accepts neither `$` nor `%`
- **THEN** the outcome is `created` (`TestSizeOfAnUnknownText` in `internal/simulate`)

### Requirement: An unknown text that could pass the size limit is undecided
When a variable of a created job refers to a text the context does not give, that text SHALL count for the longest one GitLab accepts. If the expanded variables could then pass 10 MiB, the outcome SHALL be `undecided`, and the diagnostic SHALL name the text and its bound, or say that no bound is known. If they could not, the text SHALL change nothing.

#### Scenario: Commit message, many times
- **WHEN** a created job refers 11 times to `$CI_COMMIT_MESSAGE`, which GitLab cuts at 1,000,000 bytes at most, and the context does not give it
- **THEN** the outcome is `undecided` and the diagnostic names `CI_COMMIT_MESSAGE`; with 10 references it is `created` (`TestSizeOfAnUnknownText` in `internal/simulate`)

#### Scenario: No known bound
- **WHEN** a created job has `variables: {A: $CI_COMMIT_AUTHOR}` and the context does not give the author
- **THEN** the outcome is `undecided` and the diagnostic says that no bound is known (`TestSizeOfAnUnknownText` in `internal/simulate`)

### Requirement: References in an unknown text count for the size limit
A text the context does not give, in which GitLab expands references and whose length GitLab limits, SHALL count as full of references to the variable of the job that adds the most known bytes, whether a variable refers to the text or not. If the expanded variables could then pass 10 MiB, the outcome SHALL be `undecided` and the diagnostic SHALL name the text. A lazy or raw text SHALL NOT count, nor one without a known limit; the CLI reference SHALL say so.

#### Scenario: Project description and a long variable
- **WHEN** a created job has a variable `K` of 10,486 bytes and the context gives every text but the project's description, which GitLab limits to 2,000 characters
- **THEN** the outcome is `undecided` and the diagnostic names `CI_PROJECT_DESCRIPTION`; with 10,485 bytes it is `created` (`TestSizeOfTheReferencesInAnUnknownText` in `internal/simulate`)

#### Scenario: Lazy text
- **WHEN** a created job has a variable of 1 MiB and the context gives every text but the lazy ones, such as `CI_COMMIT_MESSAGE`
- **THEN** the outcome is `created` (`TestSizeOfTheReferencesInAnUnknownText` in `internal/simulate`)

### Requirement: A pipeline GitLab can crash on is not simulated
When GitLab can raise an error it does not rescue while it creates a job the rules keep, because the job holds a `!!binary` string that is not valid UTF-8 where GitLab writes the job's definition, `simulate` SHALL report it as not checked, naming the job, the keyword and the cause, SHALL NOT list the job as created, and SHALL exit 2. An error of the jobs that GitLab reports before that crash SHALL still be reported. A job the rules leave out SHALL change nothing.

#### Scenario: Script that is not valid UTF-8
- **WHEN** the pipeline has the job `j: {script: !!binary "//5B"}`
- **THEN** the outcome is `undecided`, `TOOL001` names `j` and its `script`, and `simulate` exits 2 (golden `simulate-binary-script`)

#### Scenario: The job is left out
- **WHEN** the rules of that job have `when: never` and another job is created
- **THEN** the outcome is `created` and `simulate` exits 0 (golden `simulate-binary-left-out`)

### Requirement: A text the database refuses is not simulated
`simulate` SHALL report as not checked, with the cause, and exit 2, when one of these is not valid UTF-8: the name of a job the rules keep, its stage name, the name of any job it `needs` in the pipeline, dropped or not, or the `workflow:name` once expanded. It SHALL NOT list that job as created. A text GitLab never saves SHALL change nothing. The dry run accepts these texts; the answer rests on the refusal of GitLab's database, as no saved pipeline was observed.

#### Scenario: Job name that is not valid UTF-8
- **WHEN** the configuration has a job named `!!binary "//5B"` and a job `k`
- **THEN** the outcome is `undecided`, `TOOL001` says that the name is not valid UTF-8, and `simulate` exits 2 (golden `simulate-binary-name`)

#### Scenario: Stage name that is not valid UTF-8
- **WHEN** a job the rules keep is in a stage named `!!binary "//5B"`
- **THEN** the outcome is `undecided` and `simulate` exits 2 (no recorded case: a dry run does not save the pipeline; `TestNameNotUTF8` in `internal/simulate`)

#### Scenario: Dropped need that is not valid UTF-8
- **WHEN** a job has `needs: [{job: !!binary "//5B", optional: true}]` and no such job exists
- **THEN** the outcome is `undecided` and `simulate` exits 2 (`TestNameNotUTF8` in `internal/simulate`)

#### Scenario: Pipeline name that is not valid UTF-8
- **WHEN** the configuration has `workflow: {name: !!binary "//5B"}`
- **THEN** the outcome is `undecided` and `simulate` exits 2 (`TestNameNotUTF8` in `internal/simulate`)

#### Scenario: Text that is not saved
- **WHEN** a created job has `cache: {key: {files: [!!binary "//5B"], prefix: p}}`
- **THEN** the outcome is `created` and `simulate` exits 0 (`TestInvalidUTF8` in `internal/simulate`)

### Requirement: Exit codes say whether the question was answered
`simulate` SHALL exit 0 when every decision was made, whether or not a pipeline or a job is created; 1 on a certain error GitLab would report (an invalid configuration, refused pipeline variables, or a `config_error` while seeding) or a `crash`; 2 when something is undecided or was not checked and no error is certain; 3 on a usage or internal error.

#### Scenario: Filtered pipeline
- **WHEN** `workflow:rules` excludes the pipeline
- **THEN** the output says so and `simulate` exits 0 (golden `simulate-workflow-filtered`)

#### Scenario: Undecided job
- **WHEN** one job's rule reads a fact the context does not give
- **THEN** the other jobs are decided, that job is `undecided`, and `simulate` exits 2 (golden `simulate-undecided-labels`)

### Requirement: Every job has a decision record
The output SHALL list every normalised job (after `parallel` expansion), in stage order and then in configuration order. Each SHALL have `created` (true, false, or null when undecided) and a decision record. A created job SHALL also have its `when`, `allow_failure`, `start_in` when set, and `needs` as the pipeline would hold them, each with where the value was written, and a `failure_reason` when GitLab creates it already failed.

#### Scenario: Job dropped by its rules
- **WHEN** no rule of job `deploy` matches
- **THEN** `deploy` is listed with `created: false` and a record saying that no rule matched, with each rule's position and the clause that failed (golden `simulate-branch`)

#### Scenario: Value from the matching rule
- **WHEN** the matching rule has `when: manual` and the job `when: on_success`
- **THEN** the job's `when` is `manual`, at the rule's position (fixture `rules/when-from-rule`, golden `simulate-rule-when`)

#### Scenario: Parallel jobs
- **WHEN** `test` has `parallel: 2`
- **THEN** `test 1/2` and `test 2/2` each have a record (fixture `simulate/parallel`)

### Requirement: JSON output has a fixed shape
With `--format json`, `data` SHALL hold, in this order, `context` (file label, source, ref), `pipeline` (`outcome`, `message`, `errors`), `workflow` (a decision record), `stages` (the stages that hold a created job) and `jobs`. A decision record SHALL hold `outcome`, `matched`, `position`, `default` (true when no rule decided) and `clauses`, each with `rule`, `kind`, `expression`, `result`, `reason`, `variables`, `comparisons`, `files` and `position`. A masked value SHALL never appear.

#### Scenario: Two runs
- **WHEN** `simulate --format json` runs twice on the same files
- **THEN** both outputs are byte-identical (golden `simulate-json`)

#### Scenario: Masked variable in an expression
- **WHEN** a rule compares a masked variable
- **THEN** the record names the variable and shows `[MASKED]` for its value (golden `simulate-masked`)

### Requirement: Text output answers which and why
Text output SHALL give the pipeline outcome and the workflow decision, then the created jobs by stage with their `when`, then the jobs not created and the undecided jobs, each with one line naming the deciding rule or policy, its position, the clause, and the values read with their source.

#### Scenario: Reason of an excluded job
- **WHEN** a job's only rule is `if: $CI_COMMIT_BRANCH == "main"` and the branch is `dev`
- **THEN** its line names `rules[0]`, its position, the expression, and `CI_COMMIT_BRANCH="dev"` from the context (golden `simulate-text`)

### Requirement: Needs are checked against the jobs created
For each created job, a need that is not optional and names a job not created SHALL give GitLab's error and the outcome `config_error`; an optional one SHALL be dropped from the job's `needs`. A need SHALL be looked up among the created jobs of earlier stages and of the job's own stage. More needs than the limit (50 by default) SHALL give GitLab's error. All errors SHALL be reported in job order, joined as GitLab joins them.

#### Scenario: Missing need
- **WHEN** `b` needs `a` and rules drop `a`
- **THEN** the outcome is `config_error` with ``'b' job needs 'a' job, but 'a' does not exist in the pipeline. This might be because of the only, except, or rules keywords. To need a job that sometimes does not exist in the pipeline, use needs:optional.`` and `simulate` exits 1 (fixture `simulate/needs-missing`)

#### Scenario: Optional need
- **WHEN** `b` needs `{job: a, optional: true}` and rules drop `a`
- **THEN** `b` is created without the need, and the output says that it was dropped (fixture `simulate/needs-optional`)

#### Scenario: Job dropped with its need
- **WHEN** rules drop both `a` and `b`, and `b` needs `a`
- **THEN** no error is reported (fixture `simulate/needs-both-dropped`)

#### Scenario: Too many needs
- **WHEN** `b` lists 51 needs
- **THEN** the outcome is `config_error` with `b: one job can only need 50 others, but you have listed 51. See needs keyword documentation for more details` (fixture `simulate/needs-limit`)

### Requirement: A dropped need is listed apart
For an optional need of a job that is not in the pipeline GitLab gives no error, and it still builds the need's record. The tool SHALL list such a need under `dropped_needs` and not under `needs`, so "dropped" SHALL NOT mean that GitLab has no record of it. A job that GitLab orders by its needs (`needs: []` included) SHALL have the member `needs`, empty when no other need is left.

#### Scenario: The only need is dropped
- **WHEN** `b` needs only `{job: a, optional: true}` and rules drop `a`
- **THEN** `b` is created with `"needs": []`, and `dropped_needs` holds `a` (fixture `simulate/needs-optional`)

#### Scenario: An empty list of needs
- **WHEN** `b` has `needs: []` and `c` no `needs`
- **THEN** `b` has `"needs": []`, and `c` has no member `needs` (fixture `simulate/needs-empty-or-none`)

### Requirement: The needs checked are the job's own
The existence check and the limit SHALL read the job's `needs` keyword, not the `needs` of the matching rule, as GitLab does; the created job SHALL have the rule's `needs`.

#### Scenario: Rule replaces a missing need
- **WHEN** `b` needs `a`, `a` is dropped, and `b`'s matching rule has `needs: [c]`
- **THEN** GitLab's error about `a` is reported (fixture `simulate/rules-needs-original-checked`)

#### Scenario: Rule adds a missing need
- **WHEN** `b` has no `needs` keyword and its matching rule has `needs: [a]`, with `a` dropped
- **THEN** no error is reported and `b` is created (fixture `simulate/rules-needs-not-checked`)

### Requirement: A rule that cannot be parsed fails as GitLab fails it
A clause that raises GitLab's `ParseError` SHALL give `Failed to parse rule for <job>: <message>` and the outcome `config_error`, when another job of its stage is created. When no job of the stage is created, the job SHALL be reported as GitLab keeps it: created and already failed (`rules_parse_failure`). A job that needs it SHALL give ``'<b>' job needs '<a>' job, but the rules for '<a>' could not be evaluated: <message>``.

#### Scenario: Other jobs in the stage
- **WHEN** job `a` has `changes: {paths: [x], compare_to: nope}`, `nope` does not resolve, and job `b` of the same stage is created
- **THEN** the outcome is `config_error` with `Failed to parse rule for a: rules:changes:compare_to is not a valid ref` (fixture `simulate/parse-failure-with-others`)

#### Scenario: Alone in its stage
- **WHEN** `a` is alone in its stage and another stage has a created job
- **THEN** `a` is listed as created with `failure_reason: rules_parse_failure` and `allow_failure: true`, and the pipeline is created (fixture `simulate/parse-failure-alone`)

### Requirement: explain --why-not names the excluding decision
`explain --why-not JOB --context FILE` SHALL print the decision that kept `JOB` out: the workflow decision when the pipeline was filtered, otherwise the job's own. For a created job it SHALL say that the job is created and by which decision. It SHALL exit 0 when the question is answered, whatever the answer; 2 when the job is undecided; 1 when the configuration is invalid or GitLab refuses the pipeline's variables; 3 when no such job exists, refused variables or not.

#### Scenario: Excluded job
- **WHEN** rule 1 of `deploy` matches with `when: never`
- **THEN** the output names `deploy`, `rules[1]`, its position and the values its clauses read, and exits 0 (golden `explain-why-not`)

#### Scenario: Pipeline filtered
- **WHEN** `workflow:rules` excludes the pipeline
- **THEN** the output names the workflow rule, not a rule of the job (golden `explain-why-not-workflow`)

#### Scenario: Hidden or unknown job
- **WHEN** `JOB` is not a job of the normalised configuration
- **THEN** the tool says so and exits 3 (golden `explain-why-not-unknown`)

#### Scenario: Pipeline variables GitLab refuses
- **WHEN** a pipeline variable has a key GitLab refuses, and `JOB` is a job of the configuration
- **THEN** the tool says that the job was not evaluated and exits 1 (golden `explain-why-not-refused-variables`); for a `JOB` that does not exist it exits 3 (golden `explain-why-not-unknown-refused-variables`)

### Requirement: An error that may quote a masked value has no certain text
GitLab hides the values of masked variables in the locations its include errors quote. When an entry with only a `key`, or `variables_named_like_job_variables` in `not_known`, leaves open whether such a variable is masked, and the error quotes a text its value could be in, the outcome SHALL stay `config_error`, `message` SHALL be null, and a `RUL007` SHALL say what is missing. A quoted text without 8 characters in a row that are not spaces, nor a non-ASCII `!!binary` string, SHALL stay certain.

#### Scenario: A file that does not exist
- **WHEN** the context has `{"key": "NAME"}` and the entry includes `ci/production.yml`, which does not exist
- **THEN** the outcome is `config_error`, `message` is null and the exit code is 1

#### Scenario: Every value is given
- **WHEN** the entry `NAME` has a value and is not masked
- **THEN** `message` is GitLab's text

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
