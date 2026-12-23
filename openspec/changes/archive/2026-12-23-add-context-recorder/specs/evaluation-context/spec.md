# Spec Delta

## Purpose

Adds one form of variable entry, which the recorder needs. The schema name does not change: the form
was a usage error before.

## ADDED Requirements

### Requirement: An entry with only a key is a variable that is not known
An entry of `variables` with a `key` and no other field SHALL say that the variable may be set and that its value is not known. What reads it, its presence included, SHALL be undecided, whatever another entry or field says of that name. An entry without a `value` that has another field SHALL be a usage error. The recorder of compatibility cases SHALL refuse the entry.

#### Scenario: A rule reads it
- **WHEN** the context has `{"key": "DEPLOY"}` and a job has the rule `if: $DEPLOY`
- **THEN** the job is undecided, the message names `DEPLOY`, and the exit code is 2

#### Scenario: Another field
- **WHEN** an entry is `{"key": "DEPLOY", "origin": "project"}`
- **THEN** the tool asks for a string key and value and exits 3
