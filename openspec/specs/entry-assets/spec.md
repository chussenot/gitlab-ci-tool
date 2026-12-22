# entry-assets Specification

## Purpose

Defines `image`, `services`, `cache`, `artifacts` and `environment` as GitLab's entries
check and compose them, in their string and mapping forms, wherever they appear (top
level, `default:`, job).

## Requirements

### Requirement: image is a name or a mapping
`image` SHALL be a string or a mapping with the keys `name`, `entrypoint`, `pull_policy`, `docker`, `kubernetes` and `ports`. `name` SHALL be a non-blank string, `entrypoint` an array of strings, and `pull_policy` a string or array among `always`, `never`, `if-not-present`. `docker` and `kubernetes` SHALL be checked as the `schema-validated-keys` capability says.

#### Scenario: Mapping without a name
- **WHEN** job `a` has `image: {entrypoint: x}`
- **THEN** the messages are `jobs:a:image name should be a string`, `jobs:a:image name can't be blank`, `jobs:a:image entrypoint should be an array of strings`

#### Scenario: Unknown pull policy
- **WHEN** job `a` has `image: {name: i, pull_policy: [bogus]}`
- **THEN** the message is `jobs:a:image:pull_policy config contains unknown values: bogus`

### Requirement: image ports are refused outside the Web IDE
The `ports` key of `image` SHALL give `config contains disallowed keys: ports`, except under the metadata `with_image_ports` (set only by GitLab's Web IDE configuration, never when composing a CI file), where it SHALL be accepted.

#### Scenario: Ports
- **WHEN** job `a` has `image: {name: alpine, ports: [80]}`
- **THEN** the message is `jobs:a:image config contains disallowed keys: ports`

### Requirement: image values are mappings
The value of `image` SHALL be `{name}` for a string, with a `normalize` derivation, and `{name, entrypoint, executor_opts, ports, pull_policy}` without nulls for a mapping, `executor_opts` being the non-null `docker` and `kubernetes` keys (absent when neither is set), `ports` the value of the `ports` entry and `pull_policy` an array.

#### Scenario: Shorthand
- **WHEN** job `a` has `image: alpine`
- **THEN** its composed image is `{name: alpine}`

#### Scenario: Executor options
- **WHEN** job `a` has `image: {name: alpine, kubernetes: {}}`
- **THEN** its composed image is `{name: alpine, executor_opts: {kubernetes: {}}}`

### Requirement: services are an array of images with command, alias and variables
`services` SHALL be an array (`config should be an array`) whose items follow the image rules plus the keys `command` (the script rules), `alias` (a string) and `variables` (scalar values only). The value SHALL be the array of item values, `{name}` for a string item.

#### Scenario: Not an array
- **WHEN** job `a` has `services: x`
- **THEN** the message is `jobs:a:services config should be an array`

#### Scenario: Hash variable
- **WHEN** a service has `variables: {A: {value: x}}`
- **THEN** the message is `jobs:a:services:service:variables:a config must be a string`

#### Scenario: Mixed forms
- **WHEN** job `a` has `services: [s, {name: t, command: [c]}]`
- **THEN** its composed services are `[{name: s}, {name: t, command: [c]}]`

### Requirement: cache is a mapping or up to the setting's number of mappings
`cache` SHALL be a mapping or an array of mappings, at most `ci_max_caches_per_job` of them. The checks of the whole value (`config can only be a hash or an array`, `config no more than <limit> caches can be created`) SHALL be located at `jobs:a:caches`, and those of each cache at `jobs:a:cache`.

#### Scenario: Not a mapping or an array
- **WHEN** job `a` has `cache: x`
- **THEN** the message is `jobs:a:caches config can only be a hash or an array`

#### Scenario: Non-mapping item
- **WHEN** job `a` has `cache: [x]`
- **THEN** `jobs:a:cache config should be a hash` is reported twice

### Requirement: Each cache allows GitLab's keys and values
Each cache SHALL allow `key`, `untracked`, `paths`, `when`, `policy`, `unprotect` and `fallback_keys` (at most 5); `policy` SHALL match GitLab's unanchored pattern; `when` SHALL be among `on_success`, `on_failure`, `always`.

#### Scenario: Unanchored policy
- **WHEN** job `a` has `cache: {paths: [p], policy: nopushx}`
- **THEN** no error is reported, and the composed policy is `nopushx`

### Requirement: cache keys are names or file lists
`key` SHALL be a string without `/` and not `.` or `..` after URL-unescaping, or a mapping with exactly one of `files` and `files_commits` (1 to 2 items, or 10 and 2 with the flag `increase_ci_cache_key_files_limit`) and an optional `prefix`.

#### Scenario: Slash in key
- **WHEN** job `a` has `cache: {key: a/b}`
- **THEN** the message is `jobs:a:cache:key config cannot contain the "/" character`

#### Scenario: Too many key files
- **WHEN** job `a` has `cache: {key: {files: [a, b, c]}}`
- **THEN** the message is `jobs:a:cache:key:files config has too many items (maximum is 2)`

### Requirement: cache values are arrays with GitLab's defaults
The value of `cache` SHALL be an array of caches, each its specified keys followed by `key` (default `default`), `unprotect` (false), `policy` (`pull-push`), `when` (`on_success`) and `fallback_keys` (`[]`), the defaults recorded as `inject`.

#### Scenario: Cache defaults
- **WHEN** job `a` has `cache: {paths: [p]}`
- **THEN** its composed cache is `[{paths: [p], key: default, unprotect: false, policy: pull-push, when: on_success, fallback_keys: []}]`

### Requirement: artifacts are a mapping of GitLab's keys
`artifacts` SHALL be a mapping (its type check reported twice when it is not) with the keys `name`, `untracked`, `paths`, `reports`, `when`, `expire_in`, `expose_as`, `exclude`, `public` and `access`; `access` and `public` SHALL NOT be combined; `expose_as` SHALL require `paths` without `*` and match GitLab's pattern and length; `expire_in` SHALL be a duration or `never`; `when` and `access` SHALL take GitLab's values.

#### Scenario: Not a mapping
- **WHEN** job `a` has `artifacts: 1`
- **THEN** `jobs:a:artifacts config should be a hash` is reported twice

#### Scenario: expose_as without paths
- **WHEN** job `a` has `artifacts: {expose_as: e}`
- **THEN** the message is `jobs:a:artifacts paths can't be blank`

#### Scenario: access with public
- **WHEN** job `a` has `artifacts: {access: all, public: true}`
- **THEN** the message is `jobs:a:artifacts config these keys cannot be used together: access, public`

### Requirement: artifacts reports are path lists
`reports` SHALL be a mapping of GitLab's report types, each a string or array of strings, and `coverage_report` a mapping with a supported `coverage_format` and a `path`. The value of `artifacts` SHALL be its mapping with each report wrapped in an array.

#### Scenario: Coverage format
- **WHEN** a coverage report has `coverage_format: x`
- **THEN** the message is `jobs:a:artifacts:reports:coverage_report coverage format must be one of supported formats: cobertura, jacoco.`

### Requirement: environment is a name or a mapping
`environment` SHALL be a string or a mapping (`config should be a hash or a string`) with the keys `name`, `url`, `action`, `on_stop`, `auto_stop_in`, `kubernetes` and `deployment_tier`; `name` SHALL be present and match GitLab's environment-name pattern; `url` a string of at most 255 characters; `action` among `start`, `stop`, `prepare`, `verify`, `access`; `on_stop`, `auto_stop_in` and `deployment_tier` strings.

#### Scenario: Unknown action
- **WHEN** job `a` has `environment: {name: prod, action: bogus}`
- **THEN** the message is `jobs:a:environment action should be start, stop, prepare, verify, or access`

#### Scenario: Name with a forbidden character
- **WHEN** job `a` has `environment: production:staging`
- **THEN** the message is ``jobs:a:environment name can contain only letters, digits, '-', '_', '/', '$', '{', '}', '.', and spaces, but it cannot start or end with '/'``, once

#### Scenario: Mapping without a name
- **WHEN** job `a` has `environment: {url: u}`
- **THEN** the messages are `jobs:a:environment name can't be blank` then, twice, ``jobs:a:environment name can contain only letters, digits, '-', '_', '/', '$', '{', '}', '.', and spaces, but it cannot start or end with '/'``

### Requirement: environment values follow their form
`kubernetes` SHALL be a mapping with `namespace`, `agent`, `flux_resource_path`, `managed_resources` and `dashboard`, the last two checked as the `schema-validated-keys` capability says. The value SHALL be `{name, action: start}` for a string (`action` an `inject`) and the raw mapping otherwise; the job value SHALL also hold `environment_name`.

#### Scenario: String form
- **WHEN** job `b` has `environment: prod`
- **THEN** its composed value holds `environment: {name: prod, action: start}` and `environment_name: prod`
