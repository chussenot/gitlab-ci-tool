## MODIFIED Requirements

### Requirement: A blank environment name sets no environment variables
When the expanded name of a job's environment is empty or holds only ASCII white space, `CI_ENVIRONMENT_NAME` and the variables beside it SHALL NOT be set in the job's rules. A name that holds a null byte is a crash of GitLab (`simulation` spec).

#### Scenario: Name that expands to a space
- **WHEN** a job has `environment: $E` and `E` is one space
- **THEN** `$CI_ENVIRONMENT_NAME == null` is true (fixture `variables/environment-expands-to-space`)

#### Scenario: Name that expands to a no-break space
- **WHEN** a job has `environment: $E` and `E` is one no-break space
- **THEN** `$CI_ENVIRONMENT_NAME != null` is true (fixture `variables/environment-expands-to-nbsp`)
