## ADDED Requirements

### Requirement: A blank document or file holds only ASCII white space and null bytes
A document whose value is a string SHALL be dropped as blank only when the string holds nothing but ASCII white space and null bytes. The content of a file SHALL be empty for GitLab by the same rule. A Unicode space SHALL NOT be blank in either.

#### Scenario: First document of one null byte
- **WHEN** a file is `"\0"`, `---`, then a job
- **THEN** the job is the content (fixture `yaml/blank-document-null-byte`)

#### Scenario: First document of one no-break space
- **WHEN** a file is `"\u00a0"`, `---`, then a job
- **THEN** the error is `Invalid configuration format` (fixture `yaml/blank-document-nbsp`)

#### Scenario: File of null bytes
- **WHEN** an included local file holds only null bytes and white space
- **THEN** the error is ``Local file `ci/a.yml` is empty!`` (fixture `include/local-file-of-null-byte`)
