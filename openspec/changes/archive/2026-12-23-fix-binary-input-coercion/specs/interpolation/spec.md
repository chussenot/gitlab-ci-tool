## ADDED Requirements

### Requirement: The JSON coercion reads what GitLab's parser reads
A text SHALL be coerced as Oj reads it. A form feed is white space there, a null byte after the value ends the text, and any other character after it, or a control character before it, makes the text no JSON. A `!!binary` string of JSON gives text values. A text the tool cannot decide (a number with leading zeros, a comment before the value, JSON that is not valid UTF-8) SHALL be a `TOOL` diagnostic of feature `inputs.types`.

#### Scenario: Binary string of non-ASCII JSON
- **WHEN** an array input has `default: !!binary "WyLDqSJd"` (`["é"]`)
- **THEN** its value is the list of the text `é` (fixture `inputs/binary-value-json-non-ascii`; in a job, `keywords/binary-job-input-json`)

#### Scenario: Null byte after the value
- **WHEN** an array input has the default `[1]` followed by a null byte
- **THEN** its value is `[1]` (fixture `inputs/binary-value-json-lenient`)

#### Scenario: Another value after the value
- **WHEN** an array input has the default `[1][2]` as a `!!binary` string
- **THEN** the GitLab view holds `default value is not an array` (fixture `inputs/binary-value-json-refused-after`)

#### Scenario: Leading zeros
- **WHEN** a number input has the default `01` as a `!!binary` string
- **THEN** a `TOOL` diagnostic names the JSON coercion, and `check` exits 2 (recorded in `inputs/binary-value-json-lenient-numbers`)
