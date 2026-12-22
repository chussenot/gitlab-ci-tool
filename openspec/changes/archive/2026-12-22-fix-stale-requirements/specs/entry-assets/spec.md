# Spec Delta

## MODIFIED Requirements

### Requirement: image is a name or a mapping
`image` SHALL be a string or a mapping with the keys `name`, `entrypoint`, `pull_policy`, `docker`, `kubernetes` and `ports`. `name` SHALL be a non-blank string, `entrypoint` an array of strings, and `pull_policy` a string or array among `always`, `never`, `if-not-present`. `docker` and `kubernetes` SHALL be checked as the `schema-validated-keys` capability says.

#### Scenario: Mapping without a name
- **WHEN** job `a` has `image: {entrypoint: x}`
- **THEN** the messages are `jobs:a:image name should be a string`, `jobs:a:image name can't be blank`, `jobs:a:image entrypoint should be an array of strings`

#### Scenario: Unknown pull policy
- **WHEN** job `a` has `image: {name: i, pull_policy: [bogus]}`
- **THEN** the message is `jobs:a:image:pull_policy config contains unknown values: bogus`

### Requirement: environment values follow their form
`kubernetes` SHALL be a mapping with `namespace`, `agent`, `flux_resource_path`, `managed_resources` and `dashboard`, the last two checked as the `schema-validated-keys` capability says. The value SHALL be `{name, action: start}` for a string (`action` an `inject`) and the raw mapping otherwise; the job value SHALL also hold `environment_name`.

#### Scenario: String form
- **WHEN** job `b` has `environment: prod`
- **THEN** its composed value holds `environment: {name: prod, action: start}` and `environment_name: prod`
