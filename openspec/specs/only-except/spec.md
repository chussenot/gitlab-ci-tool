# only-except Specification

## Purpose

Defines the `only` and `except` policies of a job without `rules`
(`lib/gitlab/ci/build/policy/{refs,variables,changes,kubernetes}.rb`,
`lib/gitlab/ci/pipeline/seed/build.rb`).

## Requirements

### Requirement: only must all hold, except must none hold
A job without `rules` SHALL be created when every policy of its `only` is satisfied and no policy of its `except` is. A job's `when` SHALL be its own. The entry stage's default, `only: {refs: [branches, tags]}`, SHALL apply as composed: absent when the job or `workflow` has `rules`.

#### Scenario: Default policy in a merge request pipeline
- **WHEN** a job has neither `rules`, `only` nor `except`, `workflow` has no `rules`, and a merge request pipeline is simulated
- **THEN** the job is not created and the record names the default `only` (fixture `only-except/default-merge-request`)

#### Scenario: Default policy lifted by workflow
- **WHEN** the same job runs under `workflow: {rules: [{when: always}]}`
- **THEN** the job is created (fixture `only-except/default-with-workflow`)

#### Scenario: Two policies of only
- **WHEN** a job has `only: {refs: [main], variables: [$RELEASE]}` on `main` with `RELEASE` unset
- **THEN** the job is not created and the record names the `variables` policy (fixture `only-except/only-all-policies`)

### Requirement: refs match names, kinds and sources
A `refs` policy SHALL be satisfied when any item matches: `branches` in a branch pipeline; `tags` in a tag pipeline; the pipeline source's name, without `_event`, or its plural (`merge_requests`, `schedules`, `pushes`, `web`, `api`, …); or, in branch and tag pipelines only, the exact ref name or a `/regexp/` matched with RE2. An item `pattern@path` SHALL match only when `path` is the project's full path.

#### Scenario: Source keyword
- **WHEN** a job has `only: [schedules]`
- **THEN** it is created in a scheduled pipeline and not in a push (fixtures `only-except/refs-schedules`, `only-except/refs-schedules-push`)

#### Scenario: Regexp
- **WHEN** a job has `only: ['/^release-.*$/']` and the branch is `release-1`
- **THEN** it is created (fixture `only-except/refs-regexp`)

#### Scenario: Branch name in a merge request pipeline
- **WHEN** a job has `only: [feature]` and a merge request from `feature` is simulated
- **THEN** it is not created (fixture `only-except/refs-name-merge-request`)

#### Scenario: Project path not given
- **WHEN** a job has `only: ['main@group/app']` on `main` and the context has no `project.full_path`
- **THEN** the job is undecided and the record names `project.full_path` (golden `simulate-undecided-project-path`)

### Requirement: variables policies are expressions
A `variables` policy SHALL be satisfied when any of its expressions is truthy, read against the job's variables as a rule's `if` reads them.

#### Scenario: Second expression true
- **WHEN** a job has `only: {variables: [$A, $B]}` and only `B` is set
- **THEN** the policy is satisfied and the record shows both expressions (fixture `only-except/variables-any`)

### Requirement: changes policies do not expand variables
A `changes` policy SHALL be satisfied when GitLab has no diff, or when any changed path matches any pattern with the flags of `rules:changes`. Its patterns SHALL NOT be expanded, and it SHALL have no comparison limit.

#### Scenario: Variable in a pattern
- **WHEN** a job has `only: {changes: ['$DIR/*']}`, `DIR` is `src`, and `src/a` changed
- **THEN** the job is not created (fixture `only-except/changes-no-expansion`)

#### Scenario: except changes without a diff
- **WHEN** a job has `except: {changes: [docs/*]}` and `changed_paths` is `null`
- **THEN** the job is not created (fixture `only-except/except-changes-no-diff`)

### Requirement: kubernetes reads the context
A `kubernetes: active` policy SHALL be satisfied when `project.kubernetes_active` is true, and undecided when the context does not say.

#### Scenario: Not given
- **WHEN** a job has `only: {kubernetes: active}` and the context has no `kubernetes_active`
- **THEN** the job is undecided and the record names `project.kubernetes_active` (golden `simulate-undecided-kubernetes`)
