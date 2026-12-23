# entry-trigger Specification

## Purpose

Defines the stage-6 entries of a bridge's `trigger` (`lib/gitlab/ci/config/entry/trigger.rb`,
`trigger/forward.rb`) and the `Includes`/`Include` entries that `trigger:include` shares with the
root `include:` (`includes.rb`, `include.rb`, `include/rules*.rb`, `concerns/base_include*.rb`)
([research/entries.md §3.9, §4.2](../../../docs/explanation/research/entries.md)).

## Requirements

### Requirement: trigger dispatches on its shape
A bridge's `trigger` SHALL be validated as GitLab's `Trigger` is: a string is a cross-project trigger that must not be blank, composing to `{project: <string>}`; a hash without `include` is a cross-project trigger; a hash with `include` is a same-project trigger; any other value SHALL give `<location> has to be either a string or a hash`, not lowercased. The slice-2 `TOOL` diagnostic for `trigger` SHALL go.

#### Scenario: Neither string nor hash
- **WHEN** job `bridge` has `trigger: [p]`
- **THEN** the GitLab view holds `jobs:bridge:trigger has to be either a string or a hash`

### Requirement: Cross-project and same-project triggers have their own keys
A cross-project trigger SHALL accept `project branch strategy forward inputs` (`project` a required string, `branch` a string, `strategy` `depend` or `mirror`, `inputs` a hash) and compose to `{project, branch, strategy, forward, inputs}` without null members. A same-project trigger SHALL accept `strategy include forward` and compose to `{include, strategy, forward}`, with `include` as written.

#### Scenario: Project not a string
- **WHEN** job `bridge` has `trigger: {project: 1}`
- **THEN** the GitLab view holds `jobs:bridge:trigger project should be a string`

#### Scenario: Unknown strategy
- **WHEN** job `bridge` has `trigger: {project: p, strategy: foo}`
- **THEN** the GitLab view holds `jobs:bridge:trigger strategy should be depend or mirror`

#### Scenario: Composed same-project trigger
- **WHEN** job `bridge` has `trigger: {include: child.yml, strategy: depend}`
- **THEN** the composed value of `trigger` is `{include: child.yml, strategy: depend}`

### Requirement: trigger:forward holds two booleans
`trigger:forward` SHALL accept only `yaml_variables` and `pipeline_variables`, each a boolean.

#### Scenario: Unknown forward key
- **WHEN** job `bridge` has `trigger: {project: p, forward: {foo: true}}`
- **THEN** the GitLab view holds `jobs:bridge:trigger:forward config contains unknown keys: foo`

### Requirement: Include entries validate each include location
The `Includes` entry SHALL accept a string or an array and, with a maximum size (3 under `trigger:include`), reject a longer array with `config is too long (maximum is <n>)`. Each `Include` SHALL be a string or a hash of GitLab's include keys, and SHALL report with GitLab's messages a project without `file`, a misplaced or malformed `integrity`, an `artifact` without `job`, and `rules` that are not an array of hashes.

#### Scenario: Artifact without job
- **WHEN** job `test1` has `trigger: {include: [{artifact: a.yml}]}`
- **THEN** the GitLab view holds `jobs:test1:trigger:include:include config must specify the job where to fetch the artifact from`

#### Scenario: Project without file
- **WHEN** job `test1` has `trigger: {include: [{project: p}]}`
- **THEN** the GitLab view holds `jobs:test1:trigger:include:include config must specify the file where to fetch the config from`

#### Scenario: Too many child includes
- **WHEN** job `bridge` has `trigger: {include: [a.yml, b.yml, c.yml, d.yml]}`
- **THEN** the GitLab view holds `jobs:bridge:trigger:include config is too long (maximum is 3)`

### Requirement: Include rules are checked for structure
An include's `rules` SHALL be validated as `Include::Rules` is (keys `if exists when changes`, `when` `never` or `always`); the syntax of a rule's `if` SHALL be checked.

#### Scenario: Unknown rule when
- **WHEN** job `bridge` has `trigger: {include: [{local: c.yml, rules: [{when: manual}]}]}`
- **THEN** the GitLab view holds the recorded `when` error for that rule, and no `TOOL` diagnostic is reported

#### Scenario: Invalid expression
- **WHEN** job `bridge` has `trigger: {include: [{local: c.yml, rules: [{if: '$X =='}]}]}`
- **THEN** the GitLab view holds `jobs:bridge:trigger:include:include:rules:rule if invalid expression syntax`

### Requirement: The root include entry is checked like a trigger include
When the root `include:` reaches stage 6 (the lint mode keeps a wildcard that matched no file), it SHALL be validated by the same `Includes` entry without a maximum size, and SHALL NOT produce the slice-2 `TOOL` diagnostic `include.local`. Fetching what it names stays stage 2's work.

#### Scenario: Unmatched wildcard in lint mode
- **WHEN** `include: 'ci/*.yml'` matches no file in lint mode
- **THEN** the case's GitLab-view fields equal the recording, with no `TOOL` diagnostic for `include`
