# cli Specification

## Purpose

Defines the commands a user runs on a configuration made of local files: dumping it after
any composition stage, showing the include graph, explaining one value, tracing one job and
checking it, with deterministic text and JSON output and exit codes that never claim more
than the tool has verified.

## Requirements

### Requirement: Commands read the entry file and a repository root
`dump`, `includes`, `explain`, `trace` and `check` SHALL take the entry file as an optional `FILE` argument (default `.gitlab-ci.yml`) and resolve local includes against the current directory as repository root. They SHALL NOT access the network.

#### Scenario: Default entry
- **WHEN** `gitlab-ci-tool check` runs in a directory holding `.gitlab-ci.yml`
- **THEN** that file is the entry and local includes resolve from that directory

#### Scenario: Missing entry
- **WHEN** `gitlab-ci-tool check ci.yml` runs and `ci.yml` does not exist
- **THEN** the tool prints an error naming `ci.yml` on standard error and exits 3

### Requirement: Global flags select mode, format and the GitLab profile
Every configuration command SHALL accept `--mode pipeline|lint` (default `pipeline`), `--format`, `--setting NAME=VALUE` and `--feature-flag NAME=BOOL`. An unknown setting or flag name, or a malformed value, SHALL be a usage error.

#### Scenario: Lint mode
- **WHEN** `check --mode lint` runs on an entry with a syntax error
- **THEN** the GitLab message has no ``` `.gitlab-ci.yml`: ``` prefix

#### Scenario: Unknown setting
- **WHEN** `--setting no_such_setting=1` is given
- **THEN** the tool names the setting on standard error and exits 3

### Requirement: dump prints the tree after a composition stage
`dump --stage loaded|included|extended|referenced|merged` SHALL print the configuration after that stage, as YAML (`--format text`, the default) or JSON. `merged` SHALL equal GitLab's `merged_yaml`, key order included. Stages after `merged` SHALL be a usage error in this slice.

#### Scenario: Merged snapshot
- **WHEN** `dump --stage merged` runs on a configuration GitLab loads
- **THEN** the output parses to a value equal to GitLab's `merged_yaml`, key order included

#### Scenario: Extended snapshot keeps references
- **WHEN** `dump --stage extended` runs on a configuration with a `!reference`
- **THEN** the reference tag is still present in the output

#### Scenario: Later stage requested
- **WHEN** `dump --stage composed` runs
- **THEN** the tool says the stage is not implemented and exits 3

### Requirement: dump --provenance annotates every value
With `--provenance`, each value SHALL be annotated with its origin: in text, the position and operation; in JSON, a `$prov` id per value, with derivations emitted once in a top-level table keyed by id and documents and include edges in another table.

#### Scenario: JSON provenance
- **WHEN** `dump --stage merged --provenance --format json` runs
- **THEN** every value carries a `$prov` id that is a key of the derivations table, and the output size is linear in the number of values

### Requirement: includes prints the include graph
`includes` SHALL print the documents and include edges in GitLab's processing order, with each edge's including file, position and index, as `--format tree` (default), `dot` or `json`. Unsupported includes SHALL appear with their `TOOL` reason.

#### Scenario: Three-file example as a tree
- **WHEN** `includes` runs on the three-file example
- **THEN** it prints `.gitlab-ci.yml` → `templates/language.yml` (include[0], line 1) → `templates/base.yml` (include[0], line 1)

#### Scenario: Unsupported include listed
- **WHEN** the entry includes a `template:` file
- **THEN** the graph shows that edge as not followed, with the `TOOL` diagnostic's reason

### Requirement: explain shows where one value comes from
`explain PATH` SHALL take a dotted path (`build.image`, `build.script[1]`) into the merged configuration and print the final value, where it was written, the operations on its way, what it overrode and the include chain of each position.

#### Scenario: Overridden image
- **WHEN** `explain build.image` runs on the three-file example
- **THEN** it prints `golang:1.25` written at `.gitlab-ci.yml:4:10`, overriding `alpine` from `templates/base.yml:2:10` via `extends` `.go-template` → `.base-template`, and the include chain of `templates/base.yml`

#### Scenario: Path not found
- **WHEN** `explain build.imag` runs
- **THEN** the tool says the path does not exist, names the nearest existing path `build.image`, and exits 3

### Requirement: trace shows the derivation of one job, key by key
`trace --job NAME` SHALL print, for each key of the job in the merged configuration, its value, its position and its derivation, including the `extends` chain with the position of each base and the include that brought each file.

#### Scenario: Three-file example
- **WHEN** `trace --job build` runs on the three-file example
- **THEN** it shows `image golang:1.25` at `.gitlab-ci.yml:4:10` overriding `alpine`, and `tags` and `script` from `templates/base.yml` via `extends .go-template → .base-template`, every value with a source position

#### Scenario: Unknown job
- **WHEN** `trace --job nope` runs
- **THEN** the tool says no such job exists and exits 3

### Requirement: where-used shows what a source line contributes to
`where-used LOCATION` SHALL take a document of the configuration, or a line of it as `FILE:LINE`, and print every value of the merged configuration whose derivation reaches that location, each with its role (`origin`, `via` or `shadowed`) and the operation and position involved.

#### Scenario: Line of an included file
- **WHEN** `where-used templates/base.yml:2` runs on the three-file example
- **THEN** it prints `.base-template.image` and `.go-template.image` as origins and `build.image` as shadowed, and exits 0

#### Scenario: Unknown document
- **WHEN** `where-used nothere.yml` runs
- **THEN** the tool names the documents of the configuration on standard error and exits 3

### Requirement: check reports both views and never claims validity in this slice
`check` SHALL print the GitLab view, then the extended view, visually separated. Because keyword validation is not implemented, it SHALL say so and SHALL NOT report a configuration as valid. `--format gitlab` SHALL answer that the CI Lint format is not implemented in this slice.

#### Scenario: Configuration without fatal errors
- **WHEN** `check` runs on a configuration that loads, includes, extends and references cleanly
- **THEN** it says keyword validation is not implemented, prints no error, and exits 2

#### Scenario: Missing include
- **WHEN** `check` runs on an entry including a missing file
- **THEN** it prints ``Local file `x` does not exist!`` in the GitLab view and exits 1

### Requirement: Exit codes are 0, 1, 2 and 3
A configuration command SHALL exit 1 when the GitLab view holds a certain error, 2 when it holds none but the result is incomplete or an error is uncertain, 3 on a usage or internal error, and 0 otherwise. `check` SHALL never exit 0 in this slice. `version` and `help` SHALL exit 0.

#### Scenario: Uncertain error only
- **WHEN** the only error follows an unsupported `remote:` include
- **THEN** `check` exits 2

#### Scenario: Usage error
- **WHEN** an unknown command or flag is given
- **THEN** the usage is printed on standard error and the tool exits 3

#### Scenario: dump of a clean configuration
- **WHEN** `dump --stage merged` runs on a configuration with no diagnostic of severity error and no unsupported feature
- **THEN** it exits 0

### Requirement: Commands outside the slice say they are not implemented
`diff`, `lock` and `simulate` SHALL print a clear not-implemented error and exit 3.

#### Scenario: simulate
- **WHEN** `gitlab-ci-tool simulate --context ctx.json` runs
- **THEN** it says `simulate` is not implemented and exits 3

### Requirement: JSON output is versioned and deterministic
JSON output SHALL carry `"schema": "gitlab-ci-tool/v1"` and a fixed key order. Every command SHALL produce byte-identical output for identical input, with no timestamp, environment or map-iteration dependence.

#### Scenario: Schema field
- **WHEN** any command runs with `--format json`
- **THEN** the top-level object has `"schema": "gitlab-ci-tool/v1"`

#### Scenario: Two runs
- **WHEN** a command runs twice on the same files
- **THEN** both outputs are byte-identical

### Requirement: version names the pinned GitLab
`version` SHALL print `gitlab-ci-tool <version>` on its first line and, on its second, `gitlab <version>-<edition> (<short commit>)` for the pinned GitLab, and exit 0.

#### Scenario: Version output
- **WHEN** `gitlab-ci-tool version` runs
- **THEN** its second line is `gitlab 19.7.0-ee (e550935b1397)`, and it exits 0
