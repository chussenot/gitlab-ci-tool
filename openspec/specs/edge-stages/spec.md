# edge-stages Specification

## Purpose

Reproduces GitLab's `Stages#inject_edge_stages!`: the `.pre` and `.post` stages GitLab adds
around a configuration's `stages:` list before the merged observation point, marked as
values GitLab synthesised.

## Requirements

### Requirement: An array of stages is wrapped in .pre and .post
When `stages:` is an array, the tool SHALL remove every `.pre` and `.post` from it, prepend `.pre` and append `.post`.

#### Scenario: Plain list
- **WHEN** `stages: [build, test]`
- **THEN** the merged `stages` is `[.pre, build, test, .post]`

#### Scenario: Edge stages written by the user
- **WHEN** `stages: [.post, build, .pre]`
- **THEN** the merged `stages` is `[.pre, build, .post]`

### Requirement: Other stages values are left unchanged
When `stages:` is absent or not an array, the tool SHALL leave the configuration unchanged at this stage; the default stage list belongs to keyword composition, which is not part of this slice.

#### Scenario: No stages key
- **WHEN** a configuration has no `stages:`
- **THEN** the merged snapshot has no `stages` key

#### Scenario: Scalar stages
- **WHEN** `stages: build`
- **THEN** the merged snapshot keeps `stages: build`

### Requirement: Injected stages are marked as synthesised
`.pre` and `.post` added by this stage SHALL carry an `inject` derivation with no source position, even when the user also wrote `.pre` or `.post` in the list.

#### Scenario: Explaining an injected stage
- **WHEN** the user runs `explain stages[0]` on `stages: [build]`
- **THEN** the output says `.pre` was added by GitLab and names no file position

### Requirement: EE policy stages are not injected
Reserved EE policy stages, which GitLab injects from instance or group policies, SHALL NOT be injected; an `info` diagnostic in the extended view SHALL state that server-side injections were not applied. It SHALL NOT make the result incomplete.

#### Scenario: EE edition pinned
- **WHEN** the pinned edition is `ee` and no injection file is given
- **THEN** the stage list contains no policy stage and an `info` diagnostic says server-side injections were not applied
