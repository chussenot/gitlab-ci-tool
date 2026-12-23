# Spec Delta

## Purpose

Defines the `--context` file: the server-side facts GitLab reads while composing a
configuration, given explicitly instead of read from the environment
([ADR-0005](../../../../../../docs/explanation/decisions/0005-explicit-external-resolution.md)
decision 3; [research/rules-expressions-variables.md §4.4,
§5](../../../../../../docs/explanation/research/rules-expressions-variables.md)). Slice 4 reads
the fields below; slice 5 adds fields for `simulate` under the same versioning rule.

## ADDED Requirements

### Requirement: The context file is versioned JSON
`--context FILE` SHALL read a JSON object whose `schema` is `gitlab-ci-tool/context/v1`. A file that does not parse, has another `schema`, or holds a field this spec does not define SHALL be a usage error naming the file and the field (exit 3). The engine SHALL read no environment variable; every fact comes from this file or from the profile's defaults.

#### Scenario: Unknown field
- **WHEN** the context file holds `"variabels": []`
- **THEN** the tool names the field `variabels` and exits 3 (golden `context-unknown-field`)

### Requirement: The context gives the configuration variables
`variables` (array, default empty) SHALL hold objects with `key` and `value` (strings), `masked` and `file` (booleans, default false; a file variable's value is the file's content), in increasing precedence, a later entry with the same key winning. They stand for GitLab's `config_variables`, the only variables include locations, `include:rules` and `expand_vars` see; YAML `variables:` never do.

#### Scenario: Variable used in a location
- **WHEN** the context gives `{"key": "DIR", "value": "ci"}` and the entry includes `$DIR/a.yml`
- **THEN** `ci/a.yml` is included (fixture `include-forms/variables-local`)

#### Scenario: A value GitLab cannot mask
- **WHEN** the context gives `{"key": "TOKEN", "value": "ab", "masked": true}`, or a masked value with a character outside `[a-zA-Z0-9_+=/@:.~-]` (GitLab's `Ci::Maskable::REGEX`)
- **THEN** every command exits 3 with a usage error naming `TOKEN` and not its value

#### Scenario: YAML variables are not seen
- **WHEN** the entry defines `variables: {DIR: ci}` and includes `$DIR/a.yml` with no context
- **THEN** the location expands to `/a.yml` (fixture `include-forms/variables-file-variable-not-seen`)

### Requirement: The context gives pipeline inputs and the project
`inputs` (object, default empty) SHALL hold the pipeline inputs given to the entry's header in `pipeline` mode. `project` (object, optional) SHALL hold the analysed project's `full_path` and `sha`, used as `context_project` and `context_sha` in `includes` metadata.

#### Scenario: Context inputs
- **WHEN** the context gives `"inputs": {"env": "prod"}`
- **THEN** the entry's header receives `env` in `pipeline` mode (no recorded case: a case cannot give pipeline inputs; `TestContextInputs` in `internal/engine`)

### Requirement: The context gives the server name and changed paths
`server_fqdn` (string, default `gitlab.com`) SHALL be the host, with a non-default port and relative URL root, that component addresses must start with and that metadata URLs use. A `server_fqdn` the file gives SHALL also be the value of the variable `CI_SERVER_FQDN`, at a lower precedence than `variables`; the default SHALL NOT set it. `changed_paths` (array of strings or null, default null) SHALL be the pipeline's changed files, null meaning GitLab has no diff information.

#### Scenario: Server name for components
- **WHEN** the context gives `"server_fqdn": "gitlab.example.com"` and a component address starts with `gitlab.com/`
- **THEN** `lock` records a `component-error` outcome for the address, and `check` reports GitLab's message for it (fixture `include-forms/component-other-instance`)

#### Scenario: CI_SERVER_FQDN in a component address
- **WHEN** the context gives `"server_fqdn": "gitlab.com"`, does not set `CI_SERVER_FQDN`, and the entry includes the component `$CI_SERVER_FQDN/group/comp/build@1.2`
- **THEN** the locked `gitlab.com/group/comp/build@1.2` is included

### Requirement: Facts not given are GitLab's defaults and are reported
Without a context, the variable list and inputs SHALL be empty and changed paths unknown. A variable read by a location, a rule or `expand_vars` but not set SHALL be listed, once per run, in one `info` diagnostic of the extended view. The result SHALL stay complete: it is the result for the context given.

#### Scenario: Unset variables listed
- **WHEN** a configuration reads `$A` in a location and `$B` in an include rule, and no context is given
- **THEN** one `info` diagnostic lists `A` and `B`, and `check` does not exit 2 because of them
