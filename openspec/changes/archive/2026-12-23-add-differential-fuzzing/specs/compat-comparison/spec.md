# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: YAML syntax errors are compared by category and position`
- TO: `### Requirement: YAML syntax errors are compared by category, position and text`

## MODIFIED Requirements

### Requirement: YAML syntax errors are compared by category, position and text
When the recording's `yaml_error` is not null, the case SHALL match only when the tool's GitLab view holds exactly one error, it is a YAML syntax error, its line and column equal `yaml_error.line` and `yaml_error.column`, and its text equals the recorded error byte for byte. The policy reads both `errors` and `yaml_error`; it SHALL apply only when the tool implements both, and then counts as comparing both.

#### Scenario: Same position, different wording
- **WHEN** the recording has `yaml_error` at line 2 column 4 and the tool reports one YAML syntax error at line 2 column 4 with different text
- **THEN** the case fails, naming both texts

#### Scenario: Different line
- **WHEN** the tool reports its YAML syntax error at line 3 and the recording says line 2
- **THEN** the case fails, naming both positions

#### Scenario: Different column
- **WHEN** the tool reports its YAML syntax error at the recorded line but another column
- **THEN** the case fails, naming both positions

#### Scenario: Tool reports another kind of error
- **WHEN** the recording has a `yaml_error` and the tool reports an include error instead
- **THEN** the case fails on the error category

#### Scenario: Tool reports a second error
- **WHEN** the recording has a `yaml_error` and the tool reports the syntax error plus another error
- **THEN** the case fails, because exactly one error is expected
