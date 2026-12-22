# local-includes Specification

## Purpose

Resolves `include:local` the way GitLab's `External::Processor` and mapper do: which files
are loaded, in which order they are merged, which limits apply and which messages are
reported, recording for every document why it is part of the configuration.

## Requirements

### Requirement: Local includes are accepted in string, hash and array form
`include:` SHALL accept a string, a hash with `local:`, or an array of those. A string that is not a URL SHALL be a local include. A leading slash SHALL be removed from the location. An item that is neither a hash nor a string SHALL fail with `Each include must be a hash or a string`.

#### Scenario: Three forms
- **WHEN** one file includes `a.yml`, another `{local: /b.yml}`, another `[a.yml, {local: b.yml}]`
- **THEN** each resolves the files `a.yml` and `b.yml` at the repository root

#### Scenario: Invalid item
- **WHEN** a file holds `include: [1]`
- **THEN** processing stops with `Each include must be a hash or a string`

### Requirement: Local files are read from the working tree, never outside it
A local location SHALL resolve against the repository root given to the tool. A location that escapes the root SHALL be refused with a `SRC` diagnostic. Each read document SHALL record the sha256 of its exact bytes.

#### Scenario: Escaping path
- **WHEN** a file includes `../outside.yml`
- **THEN** a `SRC` diagnostic refuses it and no file outside the root is read

### Requirement: Local include errors use GitLab's messages
A location that is not a string SHALL fail with ``Included file `x` needs to be a string``; one whose base name does not match `.yml` or `.yaml` (any case) with ``Included file `x` does not have YAML extension!``; a missing file with ``Local file `x` does not exist!``; an empty file with ``Local file `x` is empty!``; empty parsed content with ``Included file `x` contains no configuration!``.

#### Scenario: Missing file
- **WHEN** the entry includes `ci/missing.yml`, which does not exist
- **THEN** the GitLab view holds exactly ``Local file `ci/missing.yml` does not exist!``

#### Scenario: Wrong extension
- **WHEN** the entry includes `ci/jobs.txt`
- **THEN** the GitLab view holds ``Included file `ci/jobs.txt` does not have YAML extension!``

### Requirement: Errors inside an included file name only that file
A YAML loading error in an included file SHALL be prefixed with ``` `<location>`: ```. The include chain SHALL NOT appear in the GitLab-view message; it SHALL appear in the extended view.

#### Scenario: Syntax error two levels down
- **WHEN** the entry includes `a.yml`, which includes `b.yml`, which has a syntax error
- **THEN** the GitLab message starts with ``` `b.yml`: (<unknown>): ``` and the extended view shows the chain entry → `a.yml` → `b.yml`

### Requirement: Includes are merged in GitLab's order
A file's result SHALL be `{}` deep-merged with each included file's fully expanded result in list order, then with the file's own content. Maps SHALL merge recursively; every other value, arrays and null included, SHALL replace. A key SHALL keep its first position and take its last value.

#### Scenario: Including file wins
- **WHEN** `a.yml` defines `build: {image: alpine, tags: [x]}` and the entry includes it and defines `build: {image: golang}`
- **THEN** `build` is `{image: golang, tags: [x]}`

#### Scenario: Arrays replace
- **WHEN** two included files both define `build.script`
- **THEN** `build.script` is the later file's array, not a concatenation

#### Scenario: Key order follows first definition
- **WHEN** the entry defines job `b`, then includes `a.yml`, which defines job `a`
- **THEN** the merged keys are in the order `a`, `b`, whatever the order in the entry

### Requirement: Includes are recursive and loaded per file
Each included file SHALL be loaded on its own, and its own `include:` list SHALL be expanded before it is merged into its includer. YAML anchors SHALL NOT cross files.

#### Scenario: Nested include
- **WHEN** the entry includes `a.yml`, which includes `b.yml`
- **THEN** `b.yml` is merged under `a.yml`'s own content, and that result under the entry's content

### Requirement: The include key is deleted unless the list resolved to nothing
After merging, `include` SHALL be removed from the result, except when the file's include list resolved to zero files; then the file's content SHALL be returned unchanged, `include:` included.

#### Scenario: Empty include list at the top level
- **WHEN** the entry holds `include: []` and one job
- **THEN** the merged result still has the `include` key

### Requirement: Includes are not de-duplicated and are limited in number
The same file included several times SHALL be loaded and merged each time. More than `ci_max_includes` (default 150) includes in the whole tree, repeats counted, SHALL fail with `Maximum of 150 nested includes are allowed!` (with the configured number). A cycle SHALL end at this limit.

#### Scenario: Self-include
- **WHEN** `a.yml` includes itself
- **THEN** processing stops with `Maximum of 150 nested includes are allowed!`

#### Scenario: Repeated include
- **WHEN** the entry includes `a.yml` twice
- **THEN** both occurrences count and are merged, the later one winning

### Requirement: The total size of one include list is limited
The combined size of the files of one include list SHALL be checked against `ci_max_total_yaml_size_bytes` and fail with `Total size of combined CI/CD configuration is too big`, applied per include list (per nesting level) as GitLab does. GitLab sums Ruby's `ObjectSpace.memsize_of` of each file's content, not its byte length, so the tool's sum is an approximation and the limit can differ at the boundary.

#### Scenario: Setting lowered
- **WHEN** `--setting ci_max_total_yaml_size_bytes=100` is given and one include list loads 200 bytes
- **THEN** processing stops with `Total size of combined CI/CD configuration is too big`

### Requirement: Pipeline mode wraps the entry in a synthetic include
In `pipeline` mode (the default) the entry file SHALL be processed as the single item of a synthetic `include: [{local: <entry>}]`, excluded from the include list and from the limit. In `lint` mode it SHALL be processed as raw content.

#### Scenario: YAML error in the entry, pipeline mode
- **WHEN** `.gitlab-ci.yml` has a syntax error and the mode is `pipeline`
- **THEN** the GitLab message starts with ``` `.gitlab-ci.yml`: ```

#### Scenario: YAML error in the entry, lint mode
- **WHEN** the same file is processed with `--mode lint`
- **THEN** the GitLab message starts with `(<unknown>):`, without the location prefix

### Requirement: The first error of the first invalid file is reported
The GitLab view SHALL hold exactly one include error: the first error of the first invalid file in list order, or a nested error as soon as nested expansion raises it. Every include error found SHALL be in the extended view.

#### Scenario: Two invalid siblings
- **WHEN** the entry includes `missing1.yml` then `missing2.yml`
- **THEN** the GitLab view holds only the error for `missing1.yml`, and the extended view holds both

### Requirement: Local wildcards match GitLab's regexp translation of the path
A `local:` location containing `*`, in a context with a project, SHALL be matched against that project's file paths at its SHA (the working tree at the root, a locked `project-tree` otherwise) by GitLab's translation: the path RE2-escaped, `**/` as any directories or none, `**` as any characters, `*` as any characters but `/`, anchored. `?`, `[…]` and `{…}` SHALL be literal; Ruby's `File.fnmatch` SHALL NOT be used here.

#### Scenario: Double star with a slash
- **WHEN** the entry includes `ci/**/*.yml` and the tree holds `ci/a.yml`, `ci/sub/c.yml`, `ci/sub/deeper/d.yml` and `cin/x.yml`
- **THEN** the first three are included in that order and `cin/x.yml` is not (fixture `include/wildcard-double-star-slash`)

#### Scenario: Braces are literal
- **WHEN** the entry includes `ci/{a,b}.yml` and the tree holds `ci/a.yml` and `ci/b.yml`
- **THEN** the location has no `*`, is read as a plain path, and the GitLab view holds ``Local file `ci/{a,b}.yml` does not exist!`` (fixture `include/wildcard-braces`)

### Requirement: Wildcard matches are included in path order, skipping the includer
Matches SHALL be included in bytewise path order, each keeping the include item's other keys (`rules`, `inputs`); a match equal to the including file itself SHALL be skipped; no match SHALL include nothing.

#### Scenario: Wildcard that matches its own file
- **WHEN** `ci/main.yml` includes `ci/*.yml` and the tree also holds `ci/other.yml`
- **THEN** `ci/other.yml` is included and `ci/main.yml` is not included again (fixture `include/wildcard-nested-skips-self`)

#### Scenario: No match
- **WHEN** the entry includes `ci/*.yml` and the tree holds only `ci/a.yaml`
- **THEN** nothing is included and no error is reported (fixture `include/wildcard-no-match`)

### Requirement: Include features the tool does not reproduce are reported as unsupported
These SHALL each produce a `TOOL` diagnostic naming the feature and make the result incomplete, the include skipped, not approximated: an expression construct `internal/expr` does not implement, `rules:changes:compare_to` with a ref whose diff the context does not give, an edition-dependent template lookup without a recording, and a feature flag that is off at the pin when the profile turns it on.

#### Scenario: compare_to in include rules
- **WHEN** an include item has `rules: [{changes: {paths: [a], compare_to: main}}]` and no context is given
- **THEN** a `TOOL` diagnostic says the include is neither kept nor dropped, and the result is incomplete

### Requirement: Every include form of the pin is processed
`project`, `remote`, `template`, `component` and `artifact` includes, `include:rules`, `include:inputs`, local wildcards and `$VARIABLES` in locations SHALL be processed. An external include whose content is not in the lockfile SHALL be a `SRC` diagnostic and an incomplete result, never a `TOOL` and never a fetch.

#### Scenario: Remote include not locked
- **WHEN** the entry includes `https://example.com/ci.yml` and no lock entry exists
- **THEN** a `SRC` diagnostic names the URL, no network request is made, and the result is incomplete

#### Scenario: Wildcard
- **WHEN** the entry includes `ci/*.yml`
- **THEN** the matching files are included and no `TOOL` diagnostic is reported
