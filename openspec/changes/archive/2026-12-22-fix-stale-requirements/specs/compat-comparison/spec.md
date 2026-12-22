# Spec Delta

## MODIFIED Requirements

### Requirement: Each field is compared under a fixed policy
The runner SHALL compare `valid`, `stages` and `includes` exactly; `errors` and `warnings` exactly and in order, from the tool's GitLab view only; `merged`, `composed` and `jobs` exactly, object key order included. `stamp` and `merged_yaml` SHALL NOT be compared.

#### Scenario: Key order differs
- **WHEN** the tool's `merged` has the same keys and values as the recording but jobs `b` and `a` in the opposite order
- **THEN** the case fails on `merged` and the report shows the first differing key position

#### Scenario: Extended-view diagnostic present
- **WHEN** the tool reports one GitLab-view error equal to the recording and one extra extended-view diagnostic
- **THEN** `errors` matches, because extended-view diagnostics are not compared

#### Scenario: Error order differs
- **WHEN** the tool reports the recorded errors in a different order
- **THEN** the case fails on `errors`
