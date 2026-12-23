## ADDED Requirements

### Requirement: A remote file is read by the charset of its response
A remote file that is not all ASCII SHALL be read as UTF-8 when its lock entry says `UTF-8`, and converted from Latin-1 when it says `ISO-8859-1`. When it says `""`, `ASCII-8BIT` or a name Ruby does not know, it SHALL be read as UTF-8, a byte-order mark SHALL NOT be stripped, and invalid bytes SHALL give Psych's syntax error.

#### Scenario: UTF-8 text served as Latin-1
- **WHEN** a file with a job `café` is served as `iso-8859-1`
- **THEN** the job is `cafÃ©` (fixture `include-forms/remote-charset-latin1`)

#### Scenario: No charset, invalid UTF-8
- **WHEN** a file with the byte 0xE9 is served without a charset
- **THEN** the GitLab view holds `incomplete UTF-8 octet sequence` (fixture `include-forms/remote-charset-none-invalid`)

#### Scenario: No charset, byte-order mark
- **WHEN** a file of two jobs that starts with a byte-order mark is served without a charset
- **THEN** only the first job exists (fixture `include-forms/remote-charset-none-bom`)

### Requirement: A remote file whose charset is unknown or not read is not checked
A remote file SHALL be reported as not checked (`TOOL001`, `include.remote`) when it is not all ASCII and its lock entry has no `charset`, the message naming `lock --allow-network`; when it is not all ASCII and the charset is another one Ruby knows; and when the charset is not ASCII-compatible, whatever the content. Under any other charset an all-ASCII file SHALL be read as it is.

#### Scenario: Entry of an earlier version
- **WHEN** the lock entry of a file that holds `é` has no `charset`
- **THEN** `check` reports `TOOL001` and exits 2 (`TestRemoteCharset` in `internal/engine`)

#### Scenario: ASCII file
- **WHEN** an all-ASCII file is served as `windows-1252`
- **THEN** it is read as it is (fixture `include-forms/remote-charset-ascii-body`)

### Requirement: A remote file its charset makes invalid is a crash of GitLab
A remote file served as `UTF-8` that is not valid UTF-8, or as `US-ASCII` that is not all ASCII, SHALL be reported as a crash of GitLab (`INC031`) in `pipeline` mode, and as not checked (`TOOL001`, `include.remote`) in `lint` mode.

#### Scenario: Latin-1 text served as UTF-8
- **WHEN** a file with the byte 0xE9 is served as `utf-8`
- **THEN** the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `include-forms/remote-charset-utf8-invalid`)
