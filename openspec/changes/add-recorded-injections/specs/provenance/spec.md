# Spec Delta

## MODIFIED Requirements

### Requirement: Every leaf derivation ends at a position or an injection
Every path through `inputs` from a final value SHALL end at a `parse` derivation with a valid position in a known document, at an `inject` derivation, or, for a value of a recorded injection, at a `policy-inject` derivation. No derivation SHALL be empty or dangling.

#### Scenario: Completeness on every fixture
- **WHEN** the completeness check runs on every compatibility case
- **THEN** no final value has a path ending elsewhere

#### Scenario: Broken derivation is caught
- **WHEN** a test removes the position from one `parse` derivation
- **THEN** the completeness check fails and names the value

### Requirement: Every value has exactly one derivation
Every value node SHALL point to exactly one derivation with the stage that produced it, its position when it has one, the derivations of its inputs and of what it shadowed, detail, and one of these operations: `parse`, `coerce`, `alias`, `yaml-merge`, `duplicate-key`, `interpolate`, `input-default`, `include-merge`, `override`, `extends`, `reference`, `flatten`, `inject`, `default`, `inherit-variables`, `normalize`, `matrix-expand`, `policy-inject`. Derivations SHALL form a directed acyclic graph.

#### Scenario: Freshly parsed scalar
- **WHEN** a scalar is read from a file
- **THEN** its derivation is a `parse` with the scalar's position, lexeme, style and resolved tag, and no inputs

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
