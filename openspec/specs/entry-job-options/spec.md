# entry-job-options Specification

## Purpose

Defines the stage-6 entries of the job keywords that slice 2 reported as not checked and that
are CE code at the pinned GitLab: `release`, `pages`, `publish`, `coverage`, `hooks`,
`id_tokens` and job `inputs`. Each is validated, gated, located and composed by the entry
framework of `add-entry-validation`, with GitLab's messages byte for byte
([research/entries.md §3.10, §4.1, §4.12](../../../docs/explanation/research/entries.md)).

## Requirements

### Requirement: The remaining CE job keywords are entries, not TOOL diagnostics
`release`, `pages`, `publish`, `coverage`, `hooks`, `id_tokens` and `inputs` of a job (and `hooks` and `id_tokens` of `default:`, which jobs inherit) SHALL be validated and composed as GitLab's entries are, and SHALL NOT produce the `keyword.other` `TOOL` diagnostic of slice 2. Their errors SHALL be in the GitLab view in GitLab's order, lowercased as the framework does, never de-duplicated.

#### Scenario: Release without a tag
- **WHEN** job `job` has `release: {tag_name: '', description: d}`
- **THEN** the GitLab view holds `jobs:job:release tag name can't be blank` and no `TOOL` diagnostic names `release`

#### Scenario: Inherited id_tokens
- **WHEN** `default:` has `id_tokens: {ID_TOKEN_1: {aud: a}}` and job `a` has none
- **THEN** job `a`'s composed value holds `id_tokens` with a `default` derivation pointing at the `default:` value

### Requirement: release is a hash whose assets links are not validated item by item
`release` SHALL accept the keys `tag_name tag_message name description ref released_at milestones assets`, require `tag_name` and `description`, check `released_at` as an ISO 8601 date-time and `ref` as a commit SHA or a valid Git ref, and compose `assets:links` as an array of hashes without validating each link, as GitLab never builds the link entries. A `release:` that is not a hash SHALL be a `TOOL` diagnostic: GitLab raises an exception instead of reporting a validation error.

#### Scenario: Links accepted unchecked
- **WHEN** job `job` has `release: {tag_name: v1, description: d, assets: {links: [{name: n}, {foo: 1}]}}`
- **THEN** stage 6 reports no error for the links

#### Scenario: Empty links
- **WHEN** job `job` has `release: {tag_name: v1, description: d, assets: {links: []}}`
- **THEN** the GitLab view holds `jobs:job:release:assets links can't be blank`

#### Scenario: Non-hash release
- **WHEN** job `job` has `release: v1`
- **THEN** a `TOOL` diagnostic names `release`, and `check` exits 2

### Requirement: merged takes the release rewrite
When stage 6 reports no error, the GitLab-view `merged` SHALL hold `release:assets` and `release:assets:links` as their entries rewrite them in place when the job's value is read, with a `normalize` derivation, as for the rewrites of slice 2; the slice-2 `TOOL` diagnostic for `release:assets` SHALL go.

#### Scenario: Release assets in merged
- **WHEN** a valid job has `release: {tag_name: v1, description: d, assets: {links: [{name: n, url: u}]}}`
- **THEN** `merged` equals GitLab's, and the case compares `merged` with no path masked

### Requirement: pages and publish follow GitLab's pages-job rule
`pages` SHALL be a boolean or a hash with the keys `path_prefix expire_in publish` (`path_prefix` and `publish` strings, `expire_in` a duration that also accepts `never` and skips a value with a variable). `publish` SHALL be a string and SHALL be rejected with `publish can only be used within a `pages` job` on a job that is not a pages job (a job with a present `pages:`, or a job named `pages` whose `pages:` is not `false`).

#### Scenario: Unknown pages key
- **WHEN** job `job` has `pages: {unknown: 1}`
- **THEN** the GitLab view holds `jobs:job:pages config contains unknown keys: unknown`

#### Scenario: publish outside a pages job
- **WHEN** job `job` has `publish: public` and no `pages:`
- **THEN** the GitLab view holds ``jobs:job publish can only be used within a `pages` job``

### Requirement: coverage is an RE2 regular expression stripped of its delimiters
`coverage` SHALL be a string in `/…/` form that compiles with RE2 syntax, else `config must be a regular expression with re2 syntax`; its composed value SHALL be the string without its first and last characters, as GitLab strips them.

#### Scenario: Invalid coverage
- **WHEN** job `job` has `coverage: '/(/'`
- **THEN** the GitLab view holds `jobs:job:coverage config must be a regular expression with re2 syntax`

#### Scenario: Flags kept in the value
- **WHEN** job `job` has `coverage: '/abc/i'`
- **THEN** the composed value is `abc/`

### Requirement: hooks and id_tokens are inherited whole
`hooks` SHALL be a hash with only `pre_get_sources_script` (a script, flattened), and `id_tokens` a hash of tokens each with a required `aud` (a string or an array of strings) and an optional `target_audience` (a string of 1 to 255 characters). A job SHALL inherit either from `default:` as one whole entry, never merged key by key.

#### Scenario: Unknown hook
- **WHEN** job `job` has `hooks: {x_get_something: [echo]}`
- **THEN** the GitLab view holds `jobs:job:hooks config contains unknown keys: x_get_something`

#### Scenario: Bad target audience
- **WHEN** job `rspec` has `id_tokens: {id_token_1: {aud: a, target_audience: 1}}`
- **THEN** the GitLab view holds `jobs:rspec:id_tokens:id_token_1 target audience should be a string`

### Requirement: Job inputs are checked for structure, their typing is not
A job's `inputs` SHALL be validated as GitLab's input entries are (an alphanumeric name, the keys `default description options regex type`, a required `default`, a known `type`, at most 50 options, at most 50 inputs) and composed with `type` defaulting to `string`. The checks GitLab makes by building the inputs (a default that does not match its type, its options or its regex) share the input typing of slice 4 and SHALL be a `TOOL` diagnostic when a job defines `inputs`.

#### Scenario: Missing default
- **WHEN** job `job` has `inputs: {env: {description: d}}`
- **THEN** the GitLab view holds `jobs:job:inputs:env must have a default value`

#### Scenario: Typed default not checked
- **WHEN** job `job` has `inputs: {n: {type: number, default: 1}}`
- **THEN** a `TOOL` diagnostic names the input typing, and `check` exits 2
