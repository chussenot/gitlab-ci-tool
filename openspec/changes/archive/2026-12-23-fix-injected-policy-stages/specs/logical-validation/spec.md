# Spec Delta

## MODIFIED Requirements

### Requirement: A job's stage is not reserved
After the check that it exists, a stage the project gives that is `.pipeline-policy-pre` or `.pipeline-policy-post` SHALL give ``<job> job: chosen stage `<stage>` is reserved for Pipeline Execution Policies``, as the EE recordings `testdata/compat/logic/ee-reserved-stage-pre.txtar` and `ee-reserved-stage-post.txtar` show.

#### Scenario: Reserved stage
- **WHEN** `stages: [.pipeline-policy-pre, build]` and job `a` has `stage: .pipeline-policy-pre`
- **THEN** the message is ``a job: chosen stage `.pipeline-policy-pre` is reserved for Pipeline Execution Policies``

## ADDED Requirements

### Requirement: A reserved stage given by an injection is not checked
When a recorded injection gives a job's stage and it is `.pipeline-policy-pre` or `.pipeline-policy-post`, listed in `stages` or not, stage 8 SHALL report `TOOL001` (feature `logic.stages`) naming the job and the stage, and no error about that stage. The stage order of a need or dependency from or to such a job SHALL NOT be checked.

#### Scenario: Policy jobs in both stages
- **WHEN** `check` runs with an injection whose jobs have the stages `.pipeline-policy-pre` (listed) and `.pipeline-policy-post` (not listed)
- **THEN** each is reported as not checked and the exit code is 2 (golden `check-injected-policy-stage`)

#### Scenario: A project job needs a policy job
- **WHEN** a project job needs an injected job whose stage is `.pipeline-policy-post`
- **THEN** no stage-order error is reported
