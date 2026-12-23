## MODIFIED Requirements

### Requirement: A reference tag as a merge value is an internal error
`<<: !reference [...]`, on which GitLab fails with an uncaught exception, SHALL produce an internal-error `TOOL` diagnostic.

#### Scenario: Merge of a reference
- **WHEN** a mapping holds `<<: !reference [.base]`
- **THEN** loading stops with `TOOL002`, which names the Ruby error, without a GitLab message, and `check` exits 3

### Requirement: Encoding is handled as GitLab does
A leading byte-order mark SHALL be stripped per piece. CRLF line ends SHALL behave as LF. A file that is not valid UTF-8, which GitLab converts from an encoding it guesses (a remote file: reads by its `charset`), SHALL NOT be converted: it SHALL give `YAML010`, which has no GitLab message and makes the result incomplete.

#### Scenario: Byte-order mark
- **WHEN** a file starts with a UTF-8 byte-order mark
- **THEN** it loads as if the mark were absent, and positions count from the first character after it

#### Scenario: Invalid UTF-8
- **WHEN** the entry file, or a local, project, component or remote include, contains the byte 0xFF
- **THEN** loading stops with `YAML010` (not valid UTF-8), without a GitLab message, and the result is incomplete
