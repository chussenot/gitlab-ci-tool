## ADDED Requirements

### Requirement: A null byte in a location is a crash of GitLab
A location of any type but `component` that holds a null byte SHALL be reported as a crash of GitLab (`INC029`) in `pipeline` mode, and as not checked (`TOOL001`, `include.local`) in `lint` mode. GitLab checks every location of a list before it reads a file, so the crash SHALL replace the error of a missing file before it.

#### Scenario: Null byte after a missing file
- **WHEN** the entry includes `missing.yml`, then `"a\0.yml"`
- **THEN** in `pipeline` mode the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `include/null-byte-after-missing-raises`)
