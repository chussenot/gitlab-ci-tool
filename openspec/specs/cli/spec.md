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
Every configuration command SHALL accept `--mode pipeline|lint` (default `pipeline`), `--format`, `--setting NAME=VALUE`, `--feature-flag NAME=BOOL`, `--context FILE` (`evaluation-context` spec), `--locked` and `--offline`; `lock` SHALL also accept `--allow-network`, `--allow-private-network`, `--insecure-http` and `--token-env NAME`. An unknown setting or flag name, a malformed value, an unreadable context file, or `--offline` with `--allow-network` SHALL be a usage error.

#### Scenario: Lint mode
- **WHEN** `check --mode lint` runs on an entry with a syntax error
- **THEN** the GitLab message has no ``` `.gitlab-ci.yml`: ``` prefix

#### Scenario: Unknown setting
- **WHEN** `--setting no_such_setting=1` is given
- **THEN** the tool names the setting on standard error and exits 3

#### Scenario: Offline and network together
- **WHEN** `lock --offline --allow-network` runs
- **THEN** the tool says the two flags conflict and exits 3

#### Scenario: Network flag outside lock
- **WHEN** `check --allow-network` runs
- **THEN** the tool says the flag is unknown to `check` and exits 3

### Requirement: dump prints the tree after a composition stage
`dump --stage loaded|included|extended|referenced|merged|injected|composed|normalized` SHALL print the configuration after that stage, as YAML (`--format text`, the default) or JSON. Without `--injections`, `merged` SHALL equal GitLab's `merged_yaml`, key order included. `injected` SHALL print the merged configuration with the recorded injections. `normalized` SHALL print the jobs after `parallel` expansion.

#### Scenario: Merged snapshot
- **WHEN** `dump --stage merged` runs on a configuration GitLab loads
- **THEN** the output parses to a value equal to GitLab's `merged_yaml`, key order included

#### Scenario: Normalized snapshot
- **WHEN** `dump --stage normalized` runs on a job with `parallel: 2`
- **THEN** the output holds the jobs `<name> 1/2` and `<name> 2/2` and the command does not exit 3

#### Scenario: Extended snapshot keeps references
- **WHEN** `dump --stage extended` runs on a configuration with a `!reference`
- **THEN** the reference tag is still present in the output

#### Scenario: Injected snapshot
- **WHEN** `dump --stage injected --injections FILE` runs
- **THEN** the output holds the injected values (golden `dump-injected`)

#### Scenario: Later stage requested
- **WHEN** `dump --stage logic` runs
- **THEN** the tool says the stage is not implemented and exits 3

### Requirement: dump --provenance annotates every value
With `--provenance`, each value SHALL be annotated with its origin: in text, the position and operation; in JSON, a `$prov` id per value, with derivations emitted once in a top-level table keyed by id and documents and include edges in another table.

#### Scenario: JSON provenance
- **WHEN** `dump --stage merged --provenance --format json` runs
- **THEN** every value carries a `$prov` id that is a key of the derivations table, and the output size is linear in the number of values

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

### Requirement: Exit codes are 0, 1, 2 and 3
A configuration command SHALL exit 1 when the GitLab view holds a certain error, 2 when it holds none but the result is incomplete or an error is uncertain, 3 on a usage or internal error, and 0 otherwise. `check` SHALL exit 0 only when every stage ran with nothing left unchecked and no error. `version` and `help` SHALL exit 0.

#### Scenario: Uncertain error only
- **WHEN** the only error follows a `remote:` include the lockfile does not hold
- **THEN** `check` exits 2

#### Scenario: Usage error
- **WHEN** an unknown command or flag is given
- **THEN** the usage is printed on standard error and the tool exits 3

#### Scenario: dump of a clean configuration
- **WHEN** `dump --stage merged` runs on a configuration with no diagnostic of severity error and no unsupported feature
- **THEN** it exits 0

#### Scenario: Complete and valid
- **WHEN** `check` runs on a configuration every keyword of which the tool checks, and GitLab accepts it
- **THEN** the command exits 0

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

### Requirement: The Ruby GitLab runs on is a profile setting
`--setting ruby=VERSION` SHALL select the Ruby whose behaviour the tool reproduces, among the Rubies `gitlab-pin.yaml` lists. The default SHALL be the first one listed, 3.3.14. Any other version SHALL be a usage error. Every port whose answer depends on the Ruby (`Hash#inspect` in messages, Psych's integer and float resolution and its dumping of `Y` and `N`, `Kernel#Float`) SHALL follow the setting; the rest SHALL not depend on it.

#### Scenario: Default Ruby
- **WHEN** `check` runs on `job: {script: !reference {b: c}}` with no `ruby` setting
- **THEN** the GitLab view reports `!reference {"b"=>"c"} is not valid`

#### Scenario: Ruby 3.4.13
- **WHEN** the same configuration is checked with `--setting ruby=3.4.13`
- **THEN** the GitLab view reports `!reference {"b" => "c"} is not valid`

#### Scenario: A Ruby outside the pin
- **WHEN** `--setting ruby=3.3.6` is given
- **THEN** the tool names the setting and the pinned Rubies on standard error and exits 3

### Requirement: check reports both views and what it did not check
`check` SHALL print the GitLab view, then the extended view, visually separated. It SHALL report a configuration as valid only when the analysis is complete; otherwise it SHALL list what was not checked and SHALL NOT report the configuration as valid. `--format gitlab` SHALL print the CI Lint API's answer as specified by the entry-stage capability.

#### Scenario: Complete and valid configuration
- **WHEN** `check` runs on a configuration the tool checks entirely and GitLab accepts
- **THEN** it prints no error, lists nothing as not checked, and exits 0

#### Scenario: Something not checked
- **WHEN** `check` runs on a job with `rules: [{changes: {regexp: '(?!x)'}}]`
- **THEN** it lists the `regexp` as not checked, does not say the configuration is valid, and exits 2

#### Scenario: Missing include
- **WHEN** `check` runs on an entry including a missing file
- **THEN** it prints ``Local file `x` does not exist!`` in the GitLab view and exits 1

### Requirement: lock reports its result as JSON
`lock --format json` SHALL print the envelope of the other commands, its `data` holding the exit code, whether the lockfile was written, the keys of the entries added, updated, kept, pruned and dropped, and each unresolved request with its `SRC` code and reason, each list sorted by key. The format SHALL NOT change what is resolved or written, nor the exit code.

#### Scenario: One request not resolved
- **WHEN** `lock --allow-network --format json` runs on two remote includes, one of which answers 429
- **THEN** `data.added` holds the other's key, `data.unresolved` holds its key with `SRC013`, `data.written` is `true` and `lock` exits 2 (golden `lock-json`)

### Requirement: includes prints the include graph with every edge's source
`includes` SHALL print the documents and include edges in GitLab's processing order, with each edge's including file, position, index and type, as `--format tree` (default), `dot` or `json`. A followed edge SHALL name the document it loaded by its source: a path, a template name, a URL, a project file or a component address.

#### Scenario: Three-file example as a tree
- **WHEN** `includes` runs on the three-file example
- **THEN** it prints `.gitlab-ci.yml` → `templates/language.yml` (include[0], line 1) → `templates/base.yml` (include[0], line 1)

#### Scenario: Locked include
- **WHEN** the entry includes a locked remote file
- **THEN** the graph shows the edge to a document named by the file's URL; the lock entry's key and digest stay in the lockfile (golden `lock-remote`)

#### Scenario: Edge details in JSON
- **WHEN** `includes --format json` runs
- **THEN** each edge holds its expanded location, the location as written when expansion changed it, its inputs, and the assumptions and resolved fields of its lock entry (goldens `includes-expanded-location`, `includes-inputs-json`, `lock-includes-json`)

### Requirement: includes shows skipped and unfollowed edges
An edge dropped by `include:rules` SHALL appear as skipped with the rule that dropped it; an edge not followed SHALL appear with the reason of its `SRC` or `TOOL` diagnostic.

#### Scenario: Skipped include
- **WHEN** an include is dropped by `rules: [{if: $NOPE}]`
- **THEN** the graph shows that edge as skipped by `rules[0]` (golden `includes-skipped-by-rule`)

#### Scenario: Include not locked
- **WHEN** the entry includes a `project:` file with no lock entry
- **THEN** the graph shows that edge as not followed, with the `SRC` diagnostic's reason

### Requirement: simulate is a command
`simulate [FILE] --context FILE` SHALL accept the global flags of `check` that choose the root, the profile, the lockfile and the output format (text or JSON), and SHALL behave as the `simulation` spec says. It SHALL never use the network.

#### Scenario: Help
- **WHEN** `gitlab-ci-tool simulate --help` runs
- **THEN** it describes the command and its flags, and exits 0

#### Scenario: GitLab format
- **WHEN** `simulate --format gitlab` runs
- **THEN** the tool says that the format is not available for `simulate` and exits 3

### Requirement: explain takes --why-not
`explain --why-not JOB --context FILE` SHALL answer from the simulation (`simulation` spec). `--why-not` together with a path argument, or without a context that has a `pipeline`, SHALL be a usage error.

#### Scenario: No context
- **WHEN** `explain --why-not deploy` runs without `--context`
- **THEN** the tool says that a context with `pipeline` is needed and exits 3

### Requirement: check emits a Code Quality report
`check --format codequality` SHALL print a JSON array, one entry per diagnostic, with `description`, `check_name` (the code), `fingerprint`, `severity` and `location` (`path`, `lines.begin`). Errors are `critical` (`major` if uncertain), warnings `minor`, infos `info`. It SHALL exit as `check --format json` does and print no masked value.

#### Scenario: Error, warning and unchecked feature
- **WHEN** the configuration has one of each
- **THEN** the report holds an entry for each and two runs give identical bytes

#### Scenario: No diagnostic
- **WHEN** `check --format codequality` runs on a clean configuration
- **THEN** it prints `[]` and exits 0

### Requirement: A Code Quality entry names a file of the repository
An entry whose diagnostic has no position, or one outside the repository's files, SHALL take the root configuration file and line 1; an outside position SHALL start the description. The fingerprint SHALL NOT depend on line or column, and SHALL differ between entries.

#### Scenario: Unrelated line added
- **WHEN** a line unrelated to a diagnostic is added above it
- **THEN** its `lines.begin` changes and its fingerprint does not

### Requirement: --debug-stages prints the cost of each stage
Every configuration command SHALL accept `--debug-stages`. It SHALL print to standard error, in stage order, one line per stage that ran: the stage's name, its wall time and the node count of the tree the stage left, `-` when it left none. `diff` SHALL prefix each line with its side, `a` or `b`. Standard output and the exit code SHALL be the same as without the flag.

#### Scenario: Stages of check
- **WHEN** `check --debug-stages` runs on a valid configuration
- **THEN** standard error holds one line for each of `loaded`, `included`, `extended`, `referenced`, `merged`, `composed`, `normalized` and `logic`, each with a time and a node count

#### Scenario: Standard output is unchanged
- **WHEN** a command runs with and without `--debug-stages`
- **THEN** both runs print the same bytes on standard output and exit with the same code

#### Scenario: Stages that did not run
- **WHEN** `dump --stage included --debug-stages` runs
- **THEN** standard error has lines for `loaded` and `included` only

### Requirement: Loading is timed apart from including
The include stage loads every document, so `--debug-stages` SHALL give `loaded` the time spent loading all documents and `included` the rest of the include stage. The node count of `loaded` SHALL be that of the entry document, which is what `dump --stage loaded` prints.

#### Scenario: A configuration with includes
- **WHEN** `check --debug-stages` runs on an entry that includes a local file
- **THEN** the time of `included` does not contain that of `loaded`, and the node count of `included` counts the included file's values

### Requirement: completion prints a shell completion script
`completion bash|zsh|fish` SHALL print to standard output a script that makes that shell complete every command, the flags each command accepts, the values of `--mode`, `--format` and `dump --stage`, and a file or a directory where a flag or an argument is one. It SHALL read no file. No shell, an unknown shell or more than one SHALL be a usage error.

#### Scenario: Stage values in bash
- **WHEN** the script of `completion bash` is loaded and `gitlab-ci-tool dump --stage inc` is completed
- **THEN** bash proposes `included`

#### Scenario: Every command and flag
- **WHEN** a command is added, or a flag listed for a command it does not accept
- **THEN** the test of the completion table fails

#### Scenario: Unknown shell
- **WHEN** `completion tcsh` runs
- **THEN** the tool names the three shells on standard error and exits 3
