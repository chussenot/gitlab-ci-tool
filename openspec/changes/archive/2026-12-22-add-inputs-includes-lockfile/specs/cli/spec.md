# Spec Delta

## Purpose

`lock` and `diff` are implemented (`lockfile` and `semantic-diff` specs), the configuration
commands gain the flags of external resolution, and `includes` shows skipped and locked edges.

## MODIFIED Requirements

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

### Requirement: Commands outside the slice say they are not implemented
`simulate` SHALL print a clear not-implemented error and exit 3.

#### Scenario: simulate
- **WHEN** `gitlab-ci-tool simulate --context ctx.json` runs
- **THEN** it says `simulate` is not implemented and exits 3

## ADDED Requirements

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

## REMOVED Requirements

### Requirement: includes prints the include graph
**Reason**: every include form is now followed, so the graph shows sources, skipped edges and unfollowed edges instead of unsupported forms.
**Migration**: replaced by "includes prints the include graph with every edge's source" and "includes shows skipped and unfollowed edges".
