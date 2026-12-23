## MODIFIED Requirements

### Requirement: The waits on refused remote URLs count against GitLab's limit on fetching
GitLab waits 3 seconds on each `remote:` URL over `ssh` or `git`, one include after the other, and gives the fetching of all includes 30 seconds, or 90 with the feature flag `ci_config_fetch_timeout_override`. From the tenth such URL that GitLab reaches, or the thirtieth with the flag, in an `include:` list or a `spec:include`, the GitLab view SHALL hold only `Request timed out when fetching configuration files.` (`INC028`). A URL that follows an error GitLab raises on the spot SHALL NOT count.

#### Scenario: Nine refused URLs
- **WHEN** nine `remote:` includes name `ssh://` URLs
- **THEN** the GitLab view holds the first include's error (fixture `include-forms/remote-url-ssh-nine`)

#### Scenario: Ten refused URLs
- **WHEN** ten `remote:` includes name `ssh://` or `git://` URLs, across nested files and after a missing local file
- **THEN** the GitLab view holds `Request timed out when fetching configuration files.` and no other error (fixture `include-forms/remote-url-ssh-ten`)

#### Scenario: The tenth in a spec:include
- **WHEN** the tenth refused URL is in the `spec:include` of an included file
- **THEN** the GitLab view holds the timeout (fixture `include-forms/remote-url-ssh-ten-spec-include`)

#### Scenario: A nested list fails first
- **WHEN** a nested include list fails after four refused URLs and six more follow in the includer
- **THEN** the GitLab view holds the nested list's first error and no diagnostic names the limit (fixture `include-forms/remote-url-ssh-nested-first`, `TestRemoteFetchTimeout` in `internal/include`)

#### Scenario: The flag's limit
- **WHEN** 29 `remote:` includes name `ssh://` URLs and the flag is on
- **THEN** the GitLab view holds the first include's error, and with 30 the timeout (fixtures `include-forms/remote-url-ssh-override-twenty-nine`, `include-forms/remote-url-ssh-override-thirty`)
