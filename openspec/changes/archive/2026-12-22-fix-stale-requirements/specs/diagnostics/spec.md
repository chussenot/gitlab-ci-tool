# Spec Delta

## MODIFIED Requirements

### Requirement: Codes are stable stage mnemonics with three digits
A code SHALL be a mnemonic (`YAML`, `SRC`, `INP`, `INC`, `EXT`, `REF`, `KEY`, `NRM`, `LOG`, `LINT`, `TOOL`) followed by three digits. A code SHALL never be reused or renumbered; a retired code SHALL stay reserved. The reference page of codes SHALL be generated from the registry.

#### Scenario: Duplicate code added
- **WHEN** a change registers a code already in the registry
- **THEN** the registry test fails

#### Scenario: Reference page out of date
- **WHEN** the registry changes and the generated reference page is not regenerated
- **THEN** CI fails
