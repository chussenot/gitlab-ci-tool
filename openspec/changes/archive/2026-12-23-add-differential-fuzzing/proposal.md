# Proposal: differential fuzzing, and exact YAML error text

## Why

The recorded cases show what somebody thought of. [testing.md](../../../docs/explanation/testing.md)
plans a differential fuzzer that asks the tool and GitLab's own code the same mutated question and
reports every disagreement. It is also the condition
[ADR-0004](../../../docs/explanation/decisions/0004-yaml-parsing-layer.md) sets for comparing YAML
syntax errors by their exact text: until a run is clean they are compared by category and position.

## What Changes

- **`tools/difffuzz`**: mutates the committed cases, records the results with the tier-1 oracle in
  batches, compares with the comparison the replay uses, and writes each disagreement as a minimised
  case a person can read. Same seed number, same inputs.
- **YAML syntax errors are compared by exact text**, besides category and position. A difference that
  stays is a listed known difference.
- **A nightly workflow** runs the fuzzer for a fixed budget, uploads its findings and fails on an
  unknown divergence.

## Out of scope

The workflow commits nothing and opens no issue: a person turns a finding into a case. Mutations
that know GitLab's keywords; the first set works on YAML syntax and bytes.
