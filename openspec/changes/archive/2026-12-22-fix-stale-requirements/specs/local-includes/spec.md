# Spec Delta

## MODIFIED Requirements

### Requirement: Include features the tool does not reproduce are reported as unsupported
These SHALL each produce a `TOOL` diagnostic naming the feature and make the result incomplete, the include skipped, not approximated: an expression construct `internal/expr` does not implement, `rules:changes:compare_to` with a ref whose diff the context does not give, an edition-dependent template lookup without a recording, and a feature flag that is off at the pin when the profile turns it on.

#### Scenario: compare_to in include rules
- **WHEN** an include item has `rules: [{changes: {paths: [a], compare_to: main}}]` and no context is given
- **THEN** a `TOOL` diagnostic says the include is neither kept nor dropped, and the result is incomplete
