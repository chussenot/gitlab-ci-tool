# Spec Delta

## Purpose

Defines the logical validation (stage 8) of the core keywords, the way
`YamlProcessor#run_logical_validations!` (`lib/gitlab/ci/yaml_processor.rb`, its EE
override and `yaml_processor/dag.rb`) runs it at the pinned GitLab: when it runs, its five
checks (stages, dependencies, needs, environment, DAG), their messages and their order, and what the
tool does with the stage-8 checks that belong to later slices.

## ADDED Requirements

### Requirement: Logical validation runs after a valid entry stage, in GitLab's order
Stage 8 SHALL run only when stages 1 to 6 report no GitLab-view error, on `Config#jobs` (hidden jobs excluded, in configuration order) and `Config#stages`, the jobs unchanged by stage 7. For each job in turn it SHALL run the stage check, then the dependencies check, then the needs check, then the environment check; after every job, the DAG check.

#### Scenario: Entry error first
- **WHEN** job `a` has `when: bogus` and `stage: nope`
- **THEN** the GitLab view holds only the entry error, and no `LOG` diagnostic is reported

#### Scenario: Normalisation is the identity
- **WHEN** no job has `parallel` and the profile has `ci_check_limits_during_job_normalization` off, its upstream default
- **THEN** stage 8 reads the composed jobs as they are, as `Config::Normalizer` returns them unchanged

#### Scenario: Valid configuration
- **WHEN** the configuration is `{stages: [build, test, deploy], build: {stage: build, script: [x]}, test: {script: [x], needs: [build, {job: ghost, optional: true}]}, deploy: {stage: deploy, script: [x], environment: {name: prod, on_stop: stop}}, stop: {stage: deploy, script: [x], when: manual, environment: {name: prod, action: stop}}}`
- **THEN** stage 8 reports nothing and GitLab's `valid` is true

### Requirement: GitLab reports the first logical error, the extended view all of them
The GitLab view SHALL hold only the first logical error, as GitLab raises at the first, and SHALL keep the entry warnings. The extended view SHALL continue past it and report every logical error as a `LOG` diagnostic at the position of the value that caused it.

#### Scenario: Only the first logical error
- **WHEN** the configuration is `{a: {script: [x], environment: {name: e, on_stop: zz}}, b: {stage: nope, script: [x]}}`
- **THEN** the GitLab view holds only `a job: on_stop job zz is not defined`, and the extended view also reports `b`'s stage

#### Scenario: Warnings kept
- **WHEN** a job has `rules: [{when: always}]`, no `workflow:rules`, and another job needs an undefined job
- **THEN** the GitLab view holds the undefined-need error and the `rules:when` warning

### Requirement: A job's stage exists
A job's stage SHALL be one of `Config#stages` (`.pre` and `.post` included), else `<job> job: chosen stage <stage> does not exist; available stages are <stages joined by ", ">`. The implicit `stage: test` SHALL be checked like a written one.

#### Scenario: Undefined stage
- **WHEN** `stages: [build, test]` and job `rspec` has `stage: acceptance`
- **THEN** the message is `rspec job: chosen stage acceptance does not exist; available stages are .pre, build, test, .post`

#### Scenario: Implicit stage
- **WHEN** `stages: [build]` and job `a` has no `stage`
- **THEN** the message is `a job: chosen stage test does not exist; available stages are .pre, build, .post`

### Requirement: A job's stage is not reserved
After the check that it exists, a stage that is one of the reserved policy stages `.pipeline-policy-pre` and `.pipeline-policy-post` SHALL give ``<job> job: chosen stage `<stage>` is reserved for Pipeline Execution Policies``, as the EE recordings `testdata/compat/logic/ee-reserved-stage-pre.txtar` and `ee-reserved-stage-post.txtar` show.

#### Scenario: Reserved stage
- **WHEN** `stages: [.pipeline-policy-pre, build]` and job `a` has `stage: .pipeline-policy-pre`
- **THEN** the message is ``a job: chosen stage `.pipeline-policy-pre` is reserved for Pipeline Execution Policies``

### Requirement: Needed jobs exist in the same or an earlier stage
The `job` needs of a job, then those of each of its `rules`, SHALL be checked in order. A name that is not in `Config#jobs` SHALL give `<job> job: undefined need: <name>`, unless the need is `optional`, which skips it. A needed job whose stage is not in `Config#stages` or comes after the job's SHALL give `<job> job: need <name> is not defined in current or prior stages`. `cross_dependency` and `bridge` needs SHALL NOT be checked.

#### Scenario: Undefined need
- **WHEN** job `test` has `needs: [unknown_job]`
- **THEN** the message is `test job: undefined need: unknown_job`

#### Scenario: Hidden job
- **WHEN** job `a` has `needs: [.h]` and `.h` is a hidden job
- **THEN** the message is `a job: undefined need: .h`

#### Scenario: Later stage
- **WHEN** job `build` (stage `build`) has `needs: [test]` and job `test` has stage `test`
- **THEN** the message is `build job: need test is not defined in current or prior stages`

#### Scenario: Needed job's stage does not exist
- **WHEN** job `a` (stage `build`) has `needs: [b]` and the later job `b` has a stage that does not exist
- **THEN** the message is `a job: need b is not defined in current or prior stages`, because `a` is checked before `b`

#### Scenario: Rule need
- **WHEN** job `a` has `rules: [{when: always, needs: [b]}]` and `b` is in a later stage
- **THEN** the message is `a job: need b is not defined in current or prior stages`

#### Scenario: Optional need
- **WHEN** job `a` has `needs: [{job: ghost, optional: true}]` and there is no job `ghost`
- **THEN** stage 8 reports nothing for it

### Requirement: A job's dependencies exist in the same or an earlier stage
A name of a job's `dependencies` that is not in `Config#jobs` SHALL give `<job> job: undefined dependency: <name>`. A job whose stage is not in `Config#stages` or comes after the job's SHALL give `<job> job: dependency <name> is not defined in current or prior stages`. A dependency's name length SHALL NOT be checked, and an empty list SHALL be valid.

#### Scenario: Valid dependencies
- **WHEN** job `build` has stage `build`, job `test` has `dependencies: [build, test]` and job `deploy` has `dependencies: []`
- **THEN** stage 8 reports nothing and GitLab's `valid` is true

#### Scenario: Hidden job dependency
- **WHEN** job `a` has `dependencies: [.h]` and `.h` is a hidden job
- **THEN** the message is `a job: undefined dependency: .h`

#### Scenario: Dependency in a later stage
- **WHEN** job `a` (stage `build`) has `dependencies: [b]` and job `b` has stage `test`
- **THEN** the message is `a job: dependency b is not defined in current or prior stages`

### Requirement: Dependencies are checked in order, between the stage and the needs
The names of a job's `dependencies` SHALL be checked in order, after the job's stage and before its needs, as `validate_job_dependency!` checks a need with the type `dependency`.

#### Scenario: Undefined dependency
- **WHEN** job `a` has `dependencies: [ghost, ghost2]` and there is no job `ghost` or `ghost2`
- **THEN** the message is `a job: undefined dependency: ghost`, and the extended view does not report `ghost2`, as GitLab raised at `ghost`

#### Scenario: Stage before dependencies, dependencies before needs
- **WHEN** job `a` has `needs: [b]` and `dependencies: [b]`, and `b` is in a later stage
- **THEN** the message is `a job: dependency b is not defined in current or prior stages`, and the extended view also reports `a job: need b is not defined in current or prior stages`

### Requirement: A need is listed once
After every need of one list passes, a name listed more than once SHALL give `<job> has the following needs duplicated: <names joined by ", ">.`, the names in order of first appearance.

#### Scenario: Duplicated need
- **WHEN** job `a` has `needs: [{job: b, optional: true}, b]` and `b` is a job of the same stage
- **THEN** the message is `a has the following needs duplicated: b.`

#### Scenario: Stage order before duplicates
- **WHEN** job `a` has `needs: [b, b]` and `b` is in a later stage
- **THEN** the message is `a job: need b is not defined in current or prior stages`

### Requirement: An on_stop job exists and stops the same environment
For a job whose `environment` has `on_stop`, the `on_stop` job SHALL be in `Config#jobs` (`<job> job: on_stop job <name> is not defined`), SHALL have an `environment` (`… does not have environment defined`), of the same name (`… have different environment name`), with `action: stop` (`… needs to have action stop defined`), checked in this order, each `…` standing for `<job> job: on_stop job <name>`.

#### Scenario: Undefined on_stop job
- **WHEN** job `review` has `environment: {name: review, on_stop: close_review}` and there is no job `close_review`
- **THEN** the message is `review job: on_stop job close_review is not defined`

#### Scenario: No environment
- **WHEN** the `on_stop` job `close_review` has no `environment`
- **THEN** the message is `review job: on_stop job close_review does not have environment defined`

#### Scenario: Different name
- **WHEN** job `a` has `environment: {name: e, on_stop: s}` and `s` has `environment: {name: f}`
- **THEN** the message is `a job: on_stop job s have different environment name`

#### Scenario: String environment
- **WHEN** job `a` has `environment: e` and job `b` has `environment: {name: e, on_stop: a}`
- **THEN** the message is `b job: on_stop job a needs to have action stop defined`

### Requirement: needs has no cycle
The `job` needs of every job (not rule needs) SHALL be sorted as Ruby's `TSort` does, jobs and needs in order. A job reached by the search that needs itself SHALL give `The pipeline has circular dependencies: self-dependency: <job>`; otherwise the first strongly connected component of several jobs that Tarjan's algorithm completes SHALL give `The pipeline has circular dependencies: topological sort failed: [<names>]`, names in Ruby `inspect` form, in push order.

#### Scenario: Three-job cycle
- **WHEN** jobs `job_a`, `job_b`, `job_c` of one stage need `job_c`, `job_a` and `job_b` respectively
- **THEN** the message is `The pipeline has circular dependencies: topological sort failed: ["job_a", "job_c", "job_b"]`

#### Scenario: Cycle reached through another job
- **WHEN** job `a` needs `b`, `b` needs `c` and `c` needs `b`
- **THEN** the message is `The pipeline has circular dependencies: topological sort failed: ["b", "c"]`

#### Scenario: Self need
- **WHEN** job `a` needs `b` and job `b` has `needs: [b]`
- **THEN** the message is `The pipeline has circular dependencies: self-dependency: b`

### Requirement: Stage-8 checks of later slices are not run
The stage-8 checks of keywords outside the core set SHALL NOT be run or approximated: the `job` of a `trigger:include` entry, `pages:publish`, EE `identity`, needs and dependencies expanded by `parallel` (with the needs' name-length check) and the normaliser's errors. The keyword's stage-6 `TOOL` diagnostic SHALL stand for its check, so the result is incomplete. With `ci_check_limits_during_job_normalization` on in the profile, stage 7 SHALL report a `TOOL` diagnostic.

#### Scenario: Dependency on a parallel job
- **WHEN** job `a` has `parallel: 2` and job `b` has `dependencies: [a, ghost]`
- **THEN** the `TOOL` diagnostic of `parallel` stands for the normaliser's renaming, `b job: undefined dependency: ghost` is reported as not certain, and `check` exits 2

### Requirement: A logical error is certain only when nothing was skipped
A `LOG` diagnostic SHALL be certain only when stages 1 to 6 reported no `TOOL` diagnostic: a skipped check could have made GitLab stop at an entry error, or at a stage-8 check of a later slice that comes first. Otherwise it SHALL be reported as not certain.

#### Scenario: Rule expression skipped
- **WHEN** job `test` has `rules: [{if: $var == null, needs: [unknown_job]}]`
- **THEN** `test job: undefined need: unknown_job` is reported as not certain, and `check` exits 2
