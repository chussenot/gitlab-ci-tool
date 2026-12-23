## MODIFIED Requirements

### Requirement: An error that may quote a masked value has no certain text
GitLab hides the values of masked variables in the locations its include errors quote. When an entry with only a `key`, or `variables_named_like_job_variables` in `not_known`, leaves open whether such a variable is masked, and the error quotes a text its value could be in, the outcome SHALL stay `config_error`, `message` SHALL be null, and a `RUL007` SHALL say what is missing. A quoted text without 8 characters in a row that are not spaces, nor a non-ASCII `!!binary` string, SHALL stay certain.

#### Scenario: A file that does not exist
- **WHEN** the context has `{"key": "NAME"}` and the entry includes `ci/production.yml`, which does not exist
- **THEN** the outcome is `config_error`, `message` is null and the exit code is 1

#### Scenario: Every value is given
- **WHEN** the entry `NAME` has a value and is not masked
- **THEN** `message` is GitLab's text
