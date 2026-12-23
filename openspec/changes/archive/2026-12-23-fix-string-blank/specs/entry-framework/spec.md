## ADDED Requirements

### Requirement: A string is blank when it holds only ASCII white space and null bytes
Where GitLab tests an entry's value with `blank?`, `present?` or `presence`, a string SHALL be blank when it is empty or holds only spaces, `\t`, `\n`, `\v`, `\f`, `\r` and null bytes, as the gem `fast_blank` says. A Unicode space, such as U+00A0, SHALL NOT be blank.

#### Scenario: No-break space
- **WHEN** a job has `image: {name: "\u00a0"}`
- **THEN** no error is reported (fixture `keywords/blank-nbsp-image-name`)

#### Scenario: Null byte
- **WHEN** a job has `image: {name: "\0"}`
- **THEN** the message is `jobs:job:image name can't be blank` (fixture `keywords/blank-null-byte-image-name`)
