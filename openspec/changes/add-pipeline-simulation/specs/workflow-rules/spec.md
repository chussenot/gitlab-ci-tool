# Spec Delta

## Purpose

Defines `workflow:rules`, which decides whether a pipeline is created at all
(`lib/gitlab/ci/pipeline/chain/evaluate_workflow_rules.rb`,
`lib/gitlab/ci/build/context/global.rb`).

## ADDED Requirements

### Requirement: workflow:rules decide before any job
Without `workflow:rules` the pipeline SHALL go on. Otherwise the first matching rule SHALL decide: go on unless its `when` is `never`; `when` defaults to `always`; no matching rule SHALL stop the pipeline. A stopped pipeline SHALL have the outcome `filtered_by_workflow_rules` and the message `The pipeline did not run. Review the workflow:rules configuration for the pipeline.`, and no job SHALL be evaluated.

#### Scenario: Rule matches
- **WHEN** `workflow:rules` is `[{if: $CI_COMMIT_BRANCH}]` and a branch is pushed
- **THEN** the jobs are evaluated and the workflow decision is `rules[0]` (fixture `workflow-rules/branch-match`)

#### Scenario: No rule matches
- **WHEN** the same configuration runs for a tag
- **THEN** the outcome is `filtered_by_workflow_rules` with GitLab's message (fixture `workflow-rules/no-match`)

#### Scenario: when never
- **WHEN** the first matching rule has `when: never` and a later one would match
- **THEN** the pipeline is filtered by the first (fixture `workflow-rules/never-first`)

### Requirement: The workflow context has no job
Workflow rules SHALL see the predefined, instance, group, project, pipeline and schedule variables whose environment scope is `*`, and the root `variables`. They SHALL NOT see any variable whose name starts with `CI_JOB` or `CI_BUILD`, nor any job's variables. `CI_PIPELINE_IID` SHALL be an empty string.

#### Scenario: Root variable
- **WHEN** the root has `variables: {RUN: "yes"}` and the workflow rule is `if: $RUN == "yes"`
- **THEN** the pipeline goes on (fixture `workflow-rules/root-variable`)

#### Scenario: Job variable name
- **WHEN** a workflow rule has `if: $CI_JOB_NAME`
- **THEN** the clause is false (fixture `workflow-rules/no-job-variables`)

### Requirement: The matching rule's variables reach every job
The `variables` of the matching workflow rule SHALL be merged over the root `variables`, the rule winning, before jobs are evaluated, and each job SHALL receive them as its `inherit:variables` says.

#### Scenario: Workflow variable read by a job rule
- **WHEN** the matching workflow rule sets `KIND: release` and a job has `rules: [{if: $KIND == "release"}]`
- **THEN** the job is created and the record names the workflow rule as the source of `KIND` (fixture `workflow-rules/variables-to-job`)

### Requirement: An undecided or failing workflow decision stops there
An undecided workflow decision SHALL make the pipeline `undecided` and no job SHALL be evaluated. A clause that raises GitLab's `ParseError` SHALL filter the pipeline with the same message as no match, as GitLab swallows the error: the record SHALL be `excluded` with no matched rule, and its last clause SHALL be `undecided` with the error as its reason; an extended diagnostic SHALL give the error.

#### Scenario: Undecided workflow
- **WHEN** the first workflow rule reads `$CI_OPEN_MERGE_REQUESTS` and the context does not give it
- **THEN** the outcome is `undecided`, every job has `created: null`, and `simulate` exits 2 (golden `simulate-undecided-workflow`)

#### Scenario: Invalid compare_to
- **WHEN** a workflow rule has `changes: {paths: [a], compare_to: nope}` and `nope` does not resolve
- **THEN** the outcome is `filtered_by_workflow_rules`, and the extended view says that `compare_to` is not a valid ref (fixture `workflow-rules/compare-to-invalid`)
