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

## ADDED Requirements

### Requirement: Recorded injections add one operation
Besides the operations of "Every value has exactly one derivation", a value of a recorded injection SHALL have the operation `policy-inject`, at stage `injected`, with no inputs and no position.

#### Scenario: Injected scalar
- **WHEN** an injection adds a value
- **THEN** its derivation is a `policy-inject` naming the injection's kind and source
