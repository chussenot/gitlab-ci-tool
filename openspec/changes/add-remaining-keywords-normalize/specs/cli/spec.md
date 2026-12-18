## MODIFIED Requirements

### Requirement: dump prints the tree after a composition stage
`dump --stage loaded|included|extended|referenced|merged|composed|normalized` SHALL print the configuration after that stage, as YAML (`--format text`, the default) or JSON. `merged` SHALL equal GitLab's `merged_yaml`, key order included. `normalized` SHALL print the jobs after `parallel` expansion. `injected` SHALL be a usage error until edge stages are implemented.

#### Scenario: Merged snapshot
- **WHEN** `dump --stage merged` runs on a configuration GitLab loads
- **THEN** the output parses to a value equal to GitLab's `merged_yaml`, key order included

#### Scenario: Normalized snapshot
- **WHEN** `dump --stage normalized` runs on a job with `parallel: 2`
- **THEN** the output holds the jobs `<name> 1/2` and `<name> 2/2` and the command does not exit 3

#### Scenario: Extended snapshot keeps references
- **WHEN** `dump --stage extended` runs on a configuration with a `!reference`
- **THEN** the reference tag is still present in the output

#### Scenario: Later stage requested
- **WHEN** `dump --stage injected` runs
- **THEN** the tool says the stage is not implemented and exits 3

### Requirement: Exit codes are 0, 1, 2 and 3
A configuration command SHALL exit 1 when the GitLab view holds a certain error, 2 when it holds none but the result is incomplete or an error is uncertain, 3 on a usage or internal error, and 0 otherwise. `check` SHALL exit 0 only when every stage ran with nothing left unchecked and no error. `version` and `help` SHALL exit 0.

#### Scenario: Uncertain error only
- **WHEN** the only error follows an unsupported `remote:` include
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

## REMOVED Requirements

### Requirement: check reports both views and never claims validity in this slice
**Reason**: keyword validation, normalisation and the logical checks are implemented; `check` now reports a complete, valid configuration as valid.
**Migration**: replaced by "check reports both views and what it did not check".

## ADDED Requirements

### Requirement: check reports both views and what it did not check
`check` SHALL print the GitLab view, then the extended view, visually separated. It SHALL report a configuration as valid only when the analysis is complete; otherwise it SHALL list what was not checked and SHALL NOT report the configuration as valid. `--format gitlab` SHALL print the CI Lint API's answer as specified by the entry-stage capability.

#### Scenario: Complete and valid configuration
- **WHEN** `check` runs on a configuration the tool checks entirely and GitLab accepts
- **THEN** it prints no error, lists nothing as not checked, and exits 0

#### Scenario: Something not checked
- **WHEN** `check` runs on a job whose `rules:if` holds an expression
- **THEN** it lists the expression as not checked, does not say the configuration is valid, and exits 2

#### Scenario: Missing include
- **WHEN** `check` runs on an entry including a missing file
- **THEN** it prints ``Local file `x` does not exist!`` in the GitLab view and exits 1
