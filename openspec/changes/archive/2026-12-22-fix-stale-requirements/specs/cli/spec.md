# Spec Delta

## MODIFIED Requirements

### Requirement: check reports both views and what it did not check
`check` SHALL print the GitLab view, then the extended view, visually separated. It SHALL report a configuration as valid only when the analysis is complete; otherwise it SHALL list what was not checked and SHALL NOT report the configuration as valid. `--format gitlab` SHALL print the CI Lint API's answer as specified by the entry-stage capability.

#### Scenario: Complete and valid configuration
- **WHEN** `check` runs on a configuration the tool checks entirely and GitLab accepts
- **THEN** it prints no error, lists nothing as not checked, and exits 0

#### Scenario: Something not checked
- **WHEN** `check` runs on a job with `rules: [{changes: {regexp: x}}]`
- **THEN** it lists the `regexp` as not checked, does not say the configuration is valid, and exits 2

#### Scenario: Missing include
- **WHEN** `check` runs on an entry including a missing file
- **THEN** it prints ``Local file `x` does not exist!`` in the GitLab view and exits 1

### Requirement: Exit codes are 0, 1, 2 and 3
A configuration command SHALL exit 1 when the GitLab view holds a certain error, 2 when it holds none but the result is incomplete or an error is uncertain, 3 on a usage or internal error, and 0 otherwise. `check` SHALL exit 0 only when every stage ran with nothing left unchecked and no error. `version` and `help` SHALL exit 0.

#### Scenario: Uncertain error only
- **WHEN** the only error follows a `remote:` include the lockfile does not hold
- **THEN** `check` exits 2

#### Scenario: Usage error
- **WHEN** an unknown command or flag is given
- **THEN** the usage is printed on standard error and the tool exits 3

#### Scenario: dump of a clean configuration
- **WHEN** `dump --stage merged` runs on a configuration with no diagnostic of severity error and no unsupported feature
- **THEN** it exits 0

#### Scenario: Complete and valid
- **WHEN** `check` runs on a configuration every keyword of which the tool checks, and GitLab accepts it
- **THEN** the command exits 0
