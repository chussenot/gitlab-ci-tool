## ADDED Requirements

### Requirement: A remote entry records the charset of its response
A `found` `remote` entry SHALL hold `charset`, after `size`: the `charset` parameter of the response's `Content-Type`, as sent. When the response names none, it SHALL be `""` if the content is not all ASCII and absent otherwise. On any other entry it SHALL be a usage error. An entry that lacks it and whose content is not all ASCII SHALL be valid, and `lock` SHALL resolve it again.

#### Scenario: Charset named
- **WHEN** `lock --allow-network` gets `Content-Type: text/plain; charset=ISO-8859-1`
- **THEN** the entry holds `"charset": "ISO-8859-1"` (`TestRemote` in `internal/source/online`)

#### Scenario: Entry of an earlier version
- **WHEN** the lockfile holds a remote entry without `charset` whose content holds `é`, and `lock --allow-network` runs
- **THEN** the URL is requested again and the entry has the field (`TestCharsetField` in `internal/source/lock`)
