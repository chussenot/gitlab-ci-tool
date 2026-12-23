# Spec Delta

## MODIFIED Requirements

### Requirement: A reference tag as a merge value is an internal error
`<<: !reference [...]`, on which GitLab fails with an uncaught exception, SHALL produce an internal-error `TOOL` diagnostic.

#### Scenario: Merge of a reference
- **WHEN** a mapping holds `<<: !reference [.base]`
- **THEN** loading stops with `YAML010` (not valid UTF-8), without a GitLab message, and the result is incomplete and the GitLab view states that GitLab fails with a server error

## REMOVED Requirements

### Requirement: A spec header is detected and reported as unsupported
**Reason**: headers are read and inputs interpolated.
**Migration**: replaced by "A header is the first of two documents and holds spec" of the `interpolation` capability.
