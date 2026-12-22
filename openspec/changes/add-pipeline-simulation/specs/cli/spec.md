# Spec Delta

## ADDED Requirements

### Requirement: simulate is a command
`simulate [FILE] --context FILE` SHALL accept the global flags of `check` that choose the root, the profile, the lockfile and the output format (text or JSON), and SHALL behave as the `simulation` spec says. It SHALL never use the network.

#### Scenario: Help
- **WHEN** `gitlab-ci-tool simulate --help` runs
- **THEN** it describes the command and its flags, and exits 0

#### Scenario: GitLab format
- **WHEN** `simulate --format gitlab` runs
- **THEN** the tool says that the format is not available for `simulate` and exits 3

### Requirement: explain takes --why-not
`explain --why-not JOB --context FILE` SHALL answer from the simulation (`simulation` spec). `--why-not` together with a path argument, or without a context that has a `pipeline`, SHALL be a usage error.

#### Scenario: No context
- **WHEN** `explain --why-not deploy` runs without `--context`
- **THEN** the tool says that a context with `pipeline` is needed and exits 3

## REMOVED Requirements

### Requirement: Commands outside the slice say they are not implemented
**Reason**: `simulate`, the last command it named, is implemented.
**Migration**: replaced by "simulate is a command".
