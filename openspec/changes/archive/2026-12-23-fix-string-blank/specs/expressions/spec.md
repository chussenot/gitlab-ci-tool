## ADDED Requirements

### Requirement: Only ASCII white space and null bytes make a string blank
For `present?`, a string SHALL be blank when it holds only ASCII white space and null bytes. A string that holds a Unicode space SHALL be present.

#### Scenario: No-break space
- **WHEN** `A` is one no-break space
- **THEN** `$A` is true and `!$A` is false (fixture `rules/if-nbsp-value`)

#### Scenario: Null byte
- **WHEN** `A` is one null byte
- **THEN** `$A` is false and `!$A` is true (fixture `rules/if-null-byte-value`)
