# durations Specification

## Purpose

Defines how durations are read, exactly as the `gitlab_chronic_duration` 0.13.0 gem does
with GitLab's settings, so that `timeout`, `start_in`, `artifacts:expire_in` and the
other duration keywords accept and reject the same strings and yield the same seconds.

## Requirements

### Requirement: Parsing matches gitlab_chronic_duration 0.13.0 in raising mode
`rubycompat/duration` SHALL return the number of seconds the gem's `ChronicDuration.parse` returns for a string, with `raise_exceptions` true as GitLab's initializer sets it: an unparsable string is an error, the empty string is no duration. It SHALL import nothing but the standard library.

#### Scenario: Compact units
- **WHEN** `1h30m` is parsed
- **THEN** the result is 5400 seconds

#### Scenario: Bare number
- **WHEN** `3600` is parsed
- **THEN** the result is 3600 seconds

#### Scenario: Month
- **WHEN** `1 month` is parsed
- **THEN** the result is 2 592 000 seconds

#### Scenario: Unknown unit
- **WHEN** `1 fortnight` is parsed
- **THEN** the result is a parse error

#### Scenario: Empty string
- **WHEN** the empty string is parsed
- **THEN** the result is no duration, without an error

### Requirement: A duration value is a string that parses
A duration value SHALL be valid only when it is a string that parses to a duration; any other value, a parse error or no duration SHALL give `should be a duration`. `DurationParser` values (`artifacts:expire_in`) SHALL also accept `never`, case-insensitively. With the `variable` option, a value containing `$VAR`, `${VAR}` or `%VAR%` SHALL be skipped.

#### Scenario: Artifacts that never expire
- **WHEN** a job has `artifacts: {expire_in: Never}`
- **THEN** no error is reported

### Requirement: A duration limit is checked even on invalid values
With a limit, a value that is not a string, does not parse or exceeds the limit SHALL give `should not exceed the limit`, after `should be a duration` when that applies, so an invalid value gets both messages. A value equal to the limit SHALL pass.

#### Scenario: Integer timeout
- **WHEN** job `a` has `timeout: 3600`
- **THEN** the messages are `jobs:a:timeout config should be a duration` then `jobs:a:timeout config should not exceed the limit`

#### Scenario: Timeout over the limit
- **WHEN** job `a` has `timeout: 31 days`
- **THEN** the message is `jobs:a:timeout config should not exceed the limit`, the limit being `1 mo 10 hrs 29 mins 6 secs`

#### Scenario: Equal to the limit
- **WHEN** job `a` has `when: delayed` and `start_in: 1 week`
- **THEN** no error is reported

#### Scenario: Corpus
- **WHEN** the table test runs
- **THEN** at least 100 inputs, valid and invalid, recorded from the gem through the oracle, give the gem's results
