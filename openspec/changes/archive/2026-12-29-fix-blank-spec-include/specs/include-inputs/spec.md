## ADDED Requirements

### Requirement: A blank string in spec:include is a location
`spec:include` SHALL be present when its flattened list holds an item, and a string SHALL be one item, blank or not. A blank string SHALL be the location `{"local": <string>}`, which no file class takes. That error SHALL come before those of the inputs and of the `$[[ ]]` blocks.

#### Scenario: Empty string and an undeclared input
- **WHEN** a file has `spec: {include: ''}` and its content reads `$[[ inputs.x ]]`
- **THEN** the one error ends in ``{"local":""}` does not have a valid subkey for header include. Valid subkeys are: `local`, `remote`, `project` `` (fixture `header/spec-include-blank-string`)

#### Scenario: Blank string beside inline inputs
- **WHEN** `spec` holds `include: ' '` and declares the input that the content reads
- **THEN** the error is the same, for `{"local":" "}` (fixture `header/spec-include-blank-string-and-inputs`)

#### Scenario: Empty list
- **WHEN** `spec` holds `include: []` and declares the input that the content reads
- **THEN** the input is interpolated (fixture `header/spec-include-empty-list-and-inputs`)
