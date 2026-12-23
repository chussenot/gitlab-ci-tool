## ADDED Requirements

### Requirement: The size of options is Ruby's
The limit of 50 `options` of an input, in a header or in a job, SHALL apply to `options` of any type as Ruby's `size` counts them: the items of an array or a hash, the characters of a string or a symbol, the bytes of an integer. `options` without a `size` (a float, a boolean, a `!reference` in a header) SHALL be reported as a crash of GitLab (`INP017` in a header, `KEY019` in a job) in `pipeline` mode, and as not checked (`TOOL001`) in `lint` mode.

#### Scenario: A long string
- **WHEN** an input has `options` that are a string of 51 characters
- **THEN** GitLab's error ends in `cannot define more than 50 options` (fixture `inputs/options-long-string`)

#### Scenario: A float
- **WHEN** an input has `options: 1.5`
- **THEN** in `pipeline` mode the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `inputs/options-float-raises`)
