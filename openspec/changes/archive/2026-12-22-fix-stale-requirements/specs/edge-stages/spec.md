# Spec Delta

## MODIFIED Requirements

### Requirement: Other stages values are left unchanged
When `stages:` is absent or not an array, the tool SHALL leave the configuration unchanged at this stage; the default stage list comes from the entry stage.

#### Scenario: No stages key
- **WHEN** a configuration has no `stages:`
- **THEN** the merged snapshot has no `stages` key

#### Scenario: Scalar stages
- **WHEN** `stages: build`
- **THEN** the merged snapshot keeps `stages: build`
