# Proposal: an injected job in a reserved policy stage is not checked

## Why

With `--injections`, a policy job in `.pipeline-policy-pre` or `.pipeline-policy-post` was reported
invalid (bead `gct-vsc.5`), although these stages are reserved for such policies. The recordings
`logic/ee-reserved-stage-*` only show a project's own job refused there. GitLab's code outside EE
does not name the two stages: `lib/gitlab/ci/config/stages.rb` knows `.pre` and `.post`, and
`validate_job_stage!` (`lib/gitlab/ci/yaml_processor.rb:87-93`) only looks the stage up in the list.
So nothing the project may read says where they are placed or which jobs they accept.

## What Changes

- A job whose stage an injection sets to one of the two is reported as not checked (`TOOL001`,
  `logic.stages`, exit 2), whether or not `stages` lists it.
- The stage order of a need or dependency from or to such a job is not checked.
- A job the project itself puts there is still refused, as recorded.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `logical-validation`: the reserved stages, when an injection gives them.

## Impact

`internal/logic`. No recorded case is added: the behaviour with a policy is EE's.
