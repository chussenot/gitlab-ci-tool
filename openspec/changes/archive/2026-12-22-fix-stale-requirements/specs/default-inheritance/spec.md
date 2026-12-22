# Spec Delta

## MODIFIED Requirements

### Requirement: default allows only the inheritable keys
`default` SHALL allow `before_script`, `after_script`, `hooks`, `cache`, `image`, `services`, `interruptible`, `timeout`, `retry`, `tags`, `artifacts` and `id_tokens`; any other key SHALL give `default config contains unknown keys: <keys>`. `hooks` and `id_tokens` SHALL be checked as the `entry-job-options` capability says.

#### Scenario: Variables in default
- **WHEN** the configuration has `default: {variables: {A: "1"}}`
- **THEN** the message is `default config contains unknown keys: variables`

#### Scenario: Unknown hook in default
- **WHEN** the configuration has `default: {hooks: {foo: 1}}`
- **THEN** the GitLab view holds `default:hooks config contains unknown keys: foo` and no `TOOL` diagnostic is reported
