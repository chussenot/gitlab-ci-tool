# Spec Delta

## MODIFIED Requirements

### Requirement: A case declares the features that block it
A case SHALL declare, in `features:`, the feature id of every keyword or feature it uses that belongs to a slice after 2. A check SHALL fail when the tool's run of a case reports a `TOOL` diagnostic for a feature the case does not declare.

#### Scenario: Slice-2 id on a slice-3 case
- **WHEN** a case declares `keyword.core.image` and the tool reports the `TOOL` diagnostic of a `release` that is not a hash on it
- **THEN** the check fails until the case also declares `keyword.release`

#### Scenario: Expression case
- **WHEN** a case's only `TOOL` diagnostic is for an expression construct the tool cannot decide
- **THEN** it declares `expr`, and the matrix counts it under `expr` (slice 5), not against slice 3

## REMOVED Requirements

### Requirement: The runner compares O2 while later stages are missing
**Reason**: every stage is implemented; `stages` and `jobs` are compared.
**Migration**: replaced by "Each field is compared under a fixed policy" and "Fields of unimplemented stages count as not implemented" of `compat-comparison`, and "The runner compares O3" of `builds-parity`.

### Requirement: A case can pass at O2
**Reason**: the status no longer exists: a case passes when every recorded field matches.
**Migration**: replaced by "The runner compares O3" of `builds-parity`.
