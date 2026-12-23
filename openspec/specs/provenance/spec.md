# provenance Specification

## Purpose

Gives every value of the configuration, at every stage, a derivation back to the source
positions it came from, through anchors, merge keys, includes, `extends`, `!reference` and
edge stages, so the tool can say where a value was written, how it got there and what it
overrode. GitLab has no equivalent, so this capability is checked by invariants.

## Requirements

### Requirement: Positions are line, column in code points and byte offset
A source position SHALL name a document, a 1-based line, a 1-based column counted in Unicode code points, and a 0-based byte offset. Scalars SHALL carry a start and end position; a mapping key and its value SHALL carry separate positions.

#### Scenario: Multi-byte line
- **WHEN** a line is `ééé: abc`
- **THEN** the value `abc` is at column 6 and at a byte offset 3 larger than its column would suggest

#### Scenario: Key and value positions
- **WHEN** a job has `image: golang:1.25` on line 4 at column 3
- **THEN** the key `image` is at 4:3 and the value at 4:10

### Requirement: Documents and include edges record why a file is in the configuration
Each loaded document SHALL record its kind (`root`, `local`, `project`, `remote`, `template` or `component`; `inline` for a context file that gives pipeline inputs), its location as GitLab names it, its display path and the sha256 of its bytes. Each include SHALL record the including document, the position of the include item and its index in the include list.

#### Scenario: Include chain of a value
- **WHEN** a value is written in `templates/base.yml`, included by `templates/language.yml`, included by `.gitlab-ci.yml`
- **THEN** walking the include edges from its document yields `templates/base.yml` ← `templates/language.yml` (include[0]) ← `.gitlab-ci.yml` (include[0])

### Requirement: Every value has exactly one derivation
Every value node SHALL point to exactly one derivation with the stage that produced it, its position when it has one, the derivations of its inputs and of what it shadowed, detail, and one of these operations: `parse`, `coerce`, `alias`, `yaml-merge`, `duplicate-key`, `interpolate`, `input-default`, `include-merge`, `override`, `extends`, `reference`, `flatten`, `inject`, `default`, `inherit-variables`, `normalize`, `matrix-expand`. Derivations SHALL form a directed acyclic graph.

#### Scenario: Freshly parsed scalar
- **WHEN** a scalar is read from a file
- **THEN** its derivation is a `parse` with the scalar's position, lexeme, style and resolved tag, and no inputs

#### Scenario: Pipeline input of a context file
- **WHEN** the context file `ctx.json` gives the input `image` on line 4 and a job has `image: $[[ inputs.image ]]`
- **THEN** the job's `image` is an `interpolate` over two `parse` derivations, the template's and the input's, the latter at the value's line and column in `ctx.json`

#### Scenario: Coerced boolean
- **WHEN** a value is written `on`
- **THEN** its derivation is `coerce`, with the original lexeme `on` and the rule applied, over a `parse` input

#### Scenario: Alias use
- **WHEN** a value is `*base`
- **THEN** its derivation is `alias` naming the anchor and the alias position, with the anchored value as input

#### Scenario: Duplicate key
- **WHEN** a mapping repeats key `a`
- **THEN** the value of `a` has a `duplicate-key` derivation whose shadowed list holds the earlier value

#### Scenario: Value inherited through extends
- **WHEN** `build` inherits `tags` from `.base-template` through `.go-template`
- **THEN** `build.tags` has an `extends` derivation naming the chain `.go-template` → `.base-template` with each base's position

#### Scenario: Resolved reference
- **WHEN** `job.script` is resolved from `!reference [.setup, script]`
- **THEN** its derivation is `reference`, positioned at the tag, with the referenced value's derivation as input, then the tag's own derivation

#### Scenario: Reference inherited through extends
- **WHEN** `.a.script` is `!reference [.x, script]` and `job` has `extends: .a`
- **THEN** the derivation of `job.script` reaches the `extends` derivation that carried the tag to `job`, and `explain`, `trace` and `where-used` show that `extends`, while the value's origins are still only where `.x.script` was written

#### Scenario: Reference to an inherited reference
- **WHEN** `.b.script` is `!reference [.a, script]`, `.c` has `extends: .b` and `job.script` is `!reference [.c, script]`
- **THEN** `explain job.script` shows both `!reference` tags and the `extends` that carried the inner one to `.c`, and `where-used` on either tag's line or on the `extends` line lists `job.script`, while its only origin is where `.a.script` was written

#### Scenario: One value reaching a key by two routes
- **WHEN** `job` has `<<: *t` and `extends: .t`, and `.t` (anchored `&t`) writes `image: alpine`
- **THEN** `job.image` records no `override`, its only origin is where `.t.image` was written, `explain` shows both the `<<` and the `extends` as routes, and `where-used` on the `<<` line and on the `extends` line each list `job.image`

### Requirement: Overrides record what lost
Every merge that replaces a non-mapping value by one written somewhere else (includes, `extends`, merge keys, duplicate keys) SHALL produce an `override` derivation whose shadowed list holds the replaced values and whose detail names the operation that caused it. A value that arrives a second time from the same origins replaces nothing: it SHALL record both routes and no `override` (ADR-0010).

#### Scenario: Image overridden through extends
- **WHEN** `build.image: golang:1.25` in `.gitlab-ci.yml` replaces `image: alpine` from `templates/base.yml`
- **THEN** `build.image` has an `override` derivation whose winner is at `.gitlab-ci.yml:4:10` and whose shadowed value `alpine` is at `templates/base.yml:2:10`

### Requirement: Erasing provenance leaves GitLab's values
Removing all derivations from the tool's result SHALL give a value equal to the GitLab view of the same stage; provenance SHALL never change a value.

#### Scenario: Erasure on every fixture
- **WHEN** the erasure check runs on every compatibility case
- **THEN** each erased `merged` snapshot equals the tool's GitLab-view `merged`

### Requirement: Every leaf derivation ends at a position or an injection
Every path through `inputs` from a final value SHALL end at a `parse` derivation with a valid position in a known document, or at an `inject` derivation. No derivation SHALL be empty or dangling.

#### Scenario: Completeness on every fixture
- **WHEN** the completeness check runs on every compatibility case
- **THEN** no final value has a path ending elsewhere

#### Scenario: Broken derivation is caught
- **WHEN** a test removes the position from one `parse` derivation
- **THEN** the completeness check fails and names the value

### Requirement: Recorded positions are sound
For every `parse` derivation, the source bytes at the recorded span SHALL be the recorded lexeme.

#### Scenario: Soundness on every fixture
- **WHEN** the soundness check re-reads each span on every compatibility case
- **THEN** every span yields its recorded lexeme

### Requirement: Overrides are correct
For every `override` derivation, each shadowed value SHALL be at a different position from the winner; when the winner comes from an included document, removing that include SHALL make a shadowed value win.

#### Scenario: Removing the winning include
- **WHEN** a sampled override's winner comes from `b.yml` and the engine is re-run without the include of `b.yml`
- **THEN** the value at that path is the shadowed value

### Requirement: Provenance output is deterministic
Derivation and document identifiers SHALL be assigned in a deterministic traversal order, and no provenance output SHALL depend on map iteration, wall clock or scheduling.

#### Scenario: Double run
- **WHEN** `dump --stage merged --provenance --format json` runs twice, and once with `GOMAXPROCS=1`
- **THEN** the three outputs are byte-identical
