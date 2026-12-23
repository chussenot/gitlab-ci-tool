## MODIFIED Requirements

### Requirement: Encoding is handled as GitLab does
A leading byte-order mark SHALL be stripped per piece. CRLF line ends SHALL behave as LF. A file that is not valid UTF-8, which GitLab converts from an encoding it guesses, SHALL NOT be converted: it SHALL give `YAML010`, which has no GitLab message and makes the result incomplete. Its message and position SHALL name the file, and the message SHALL give the byte offset of the first invalid sequence. A remote file is read by its charset instead (`external-includes`).

#### Scenario: Byte-order mark
- **WHEN** a file starts with a UTF-8 byte-order mark
- **THEN** it loads as if the mark were absent, and positions count from the first character after it

#### Scenario: Invalid UTF-8
- **WHEN** the entry file, or a local, project or component include, contains the byte 0xFF
- **THEN** loading stops with `YAML010` (not valid UTF-8), naming that file and the byte offset of the 0xFF byte, without a GitLab message, and the result is incomplete
