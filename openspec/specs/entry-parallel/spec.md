# entry-parallel Specification

## Purpose

Defines the stage-6 entries of `parallel` (`lib/gitlab/ci/config/entry/product/parallel.rb`,
`matrix.rb`, `variables.rb`, `matrix_value.rb`) on jobs, bridges and needs: what is valid and
what each composes to. Expanding jobs from them is stage 7 (`normalization` spec)
([research/entries.md §4.11](../../../docs/explanation/research/entries.md)).

## Requirements

### Requirement: parallel is a number or a matrix
`parallel` SHALL be an integer from 1 to 200 composing to `{number: <n>}` (`config must be an integer`, `config must be greater than or equal to 1`, `config must be less than or equal to 200`), or a hash whose only and required key is `matrix`, composing to `{matrix: [<rows>]}`; anything else SHALL give `<location> should be an integer or a hash`, not lowercased. The slice-2 `TOOL` diagnostics for a job's, a bridge's and a need's `parallel` SHALL go.

#### Scenario: Out of range
- **WHEN** job `job` has `parallel: 201`
- **THEN** the GitLab view holds `jobs:job:parallel config must be less than or equal to 200`

#### Scenario: Missing matrix
- **WHEN** job `job` has `parallel: {}`
- **THEN** the GitLab view holds `jobs:job:parallel config missing required keys: matrix`

### Requirement: A context may forbid a parallel strategy
Where the context forbids a strategy (a bridge and a need allow only `matrix`), `parallel` SHALL give `config cannot use "parallel: <number>".` or `config cannot use "parallel: matrix".`.

#### Scenario: Bridge with a number
- **WHEN** job `bridge` has `trigger: p` and `parallel: 2`
- **THEN** the GitLab view holds `jobs:bridge:parallel config cannot use "parallel: <number>".`

### Requirement: A matrix row maps names to values
`parallel:matrix` SHALL be an array of hashes; each row (location `…:parallel:matrix:variables`) SHALL map names (strings, symbols or integers) to a scalar string, symbol or integer or a one-level array of them, and SHALL hold at least one entry. Booleans, floats and null SHALL be rejected. Each value SHALL compose to an array of strings. A matrix generating more than 200 jobs (the sum over rows of the product of value counts) SHALL give `config generates too many jobs (maximum is 200)`.

#### Scenario: Not an array of hashes
- **WHEN** a need has `parallel: {matrix: a}`
- **THEN** the GitLab view holds `jobs:job:needs:need:parallel:matrix config should be an array of hashes`

#### Scenario: Composed row
- **WHEN** job `job` has `parallel: {matrix: [{VAR1: 1, VAR2: [a, b]}]}`
- **THEN** the composed value of `parallel` is `{matrix: [{VAR1: ["1"], VAR2: [a, b]}]}`

#### Scenario: Too many jobs
- **WHEN** a row has three variables of six values each, so 216 jobs
- **THEN** the GitLab view holds `jobs:job:parallel:matrix config generates too many jobs (maximum is 200)`

### Requirement: Matrix value aliases follow the profile's flag
With `ci_parallel_matrix_value_alias` off (its upstream default), a matrix value given as a `{value:, alias:}` hash SHALL give `config matrix value aliases are not supported`. With the flag on in the profile, aliases, their errors and the duplicate-name check SHALL be a `TOOL` diagnostic.

#### Scenario: Alias with the flag off
- **WHEN** a row has `PROVIDER: [{value: aws, alias: a}]`
- **THEN** the GitLab view holds `jobs:job:parallel:matrix:variables config matrix value aliases are not supported`

### Requirement: A need's parallel selects matrix rows only
A need's `parallel` SHALL be the same entry, allowing only `matrix`; `needs` SHALL reject a need whose `parallel` is a number with `config cannot use "parallel: <number>".` and a need using aliases with `config parallel:matrix value aliases are not supported in needs`.

#### Scenario: Number in a need
- **WHEN** job `job` has `needs: [{job: build, parallel: 2}]`
- **THEN** the GitLab view holds `jobs:job:needs config cannot use "parallel: <number>".`
