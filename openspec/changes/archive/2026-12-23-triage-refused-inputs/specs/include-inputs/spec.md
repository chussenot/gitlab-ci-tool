## ADDED Requirements

### Requirement: A list in a spec:include list is flattened
The items of a list nested in the `spec:include` list SHALL be read as items of that list, as GitLab's header entry flattens it. A list nested in the top-level `include` SHALL stay an error.

#### Scenario: Nested list
- **WHEN** `spec:include` holds `[[{local: other.yml}, [inputs.yml]]]`
- **THEN** the inputs of both files are declared (fixture `header/spec-include-nested-list`)
