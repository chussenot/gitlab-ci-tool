# Spec Delta

## Purpose

Specifies local wildcards, which slice 1 built (`internal/include/wildcard.go`, nine
`include.local.wildcard` cases replay) while this spec still listed them as unsupported, and
replaces the list of unsupported include forms by what slice 4 leaves out (design D7).

## ADDED Requirements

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
These SHALL each produce a `TOOL` diagnostic naming the feature and make the result incomplete, the include skipped, not approximated: an expression construct `internal/expr` does not implement, `rules:changes:compare_to`, a bundled component, an edition-dependent template lookup without a recording, and a feature flag that is off at the pin when the profile turns it on.

#### Scenario: compare_to in include rules
- **WHEN** an include item has `rules: [{changes: {paths: [a], compare_to: main}}]`
- **THEN** a `TOOL` diagnostic names `rules:changes:compare_to` and the result is incomplete

### Requirement: Every include form of the pin is processed
`project`, `remote`, `template`, `component` and `artifact` includes, `include:rules`, `include:inputs`, local wildcards and `$VARIABLES` in locations SHALL be processed. An external include whose content is not in the lockfile SHALL be a `SRC` diagnostic and an incomplete result, never a `TOOL` and never a fetch.

#### Scenario: Remote include not locked
- **WHEN** the entry includes `https://example.com/ci.yml` and no lock entry exists
- **THEN** a `SRC` diagnostic names the URL, no network request is made, and the result is incomplete

#### Scenario: Wildcard
- **WHEN** the entry includes `ci/*.yml`
- **THEN** the matching files are included and no `TOOL` diagnostic is reported

## REMOVED Requirements

### Requirement: Include forms outside the slice are reported as unsupported
**Reason**: slice 4 processes every include form; what remains unsupported is narrower and named.
**Migration**: replaced by "Include features the tool does not reproduce are reported as unsupported" and "Every include form of the pin is processed".
