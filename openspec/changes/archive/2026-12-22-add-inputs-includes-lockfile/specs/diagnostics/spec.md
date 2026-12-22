# Spec Delta

## Purpose

Headers and interpolation are implemented, so the `TOOL` example that named them goes, and a
source the tool cannot read, an unlocked external include among them, is a `SRC` diagnostic.

## ADDED Requirements

### Requirement: Features outside the tool's scope produce TOOL diagnostics
When the tool meets a feature outside its scope, it SHALL emit a `TOOL` diagnostic naming the feature and its position, mark the result incomplete, and never approximate the feature's effect. An internal error SHALL also be a `TOOL` diagnostic. A source the tool cannot read, an external include missing from the lockfile among them, SHALL be a `SRC` diagnostic instead.

#### Scenario: Expression construct not implemented
- **WHEN** an `include:rules:if` uses an expression construct `internal/expr` does not implement
- **THEN** a `TOOL` diagnostic names the construct and its position, and the result is incomplete

#### Scenario: Internal error
- **WHEN** the tool meets a case GitLab answers with a server error, such as a panic in a stage
- **THEN** a `TOOL` internal-error diagnostic is reported and the result is incomplete

## REMOVED Requirements

### Requirement: Unsupported features produce TOOL diagnostics and an incomplete result
**Reason**: its example, a `spec:` header, is implemented; the requirement is restated with the `SRC` rule for unreadable sources.
**Migration**: replaced by "Features outside the tool's scope produce TOOL diagnostics".
