# Spec Delta

## MODIFIED Requirements

### Requirement: dump prints the tree after a composition stage
`dump --stage loaded|included|extended|referenced|merged|injected|composed|normalized` SHALL print the configuration after that stage, as YAML (`--format text`, the default) or JSON. Without `--injections`, `merged` SHALL equal GitLab's `merged_yaml`, key order included. `injected` SHALL print the merged configuration with the recorded injections. `normalized` SHALL print the jobs after `parallel` expansion.

#### Scenario: Merged snapshot
- **WHEN** `dump --stage merged` runs on a configuration GitLab loads
- **THEN** the output parses to a value equal to GitLab's `merged_yaml`, key order included

#### Scenario: Normalized snapshot
- **WHEN** `dump --stage normalized` runs on a job with `parallel: 2`
- **THEN** the output holds the jobs `<name> 1/2` and `<name> 2/2` and the command does not exit 3

#### Scenario: Extended snapshot keeps references
- **WHEN** `dump --stage extended` runs on a configuration with a `!reference`
- **THEN** the reference tag is still present in the output

#### Scenario: Injected snapshot
- **WHEN** `dump --stage injected --injections FILE` runs
- **THEN** the output holds the injected values (golden `dump-injected`)

#### Scenario: Later stage requested
- **WHEN** `dump --stage logic` runs
- **THEN** the tool says the stage is not implemented and exits 3
