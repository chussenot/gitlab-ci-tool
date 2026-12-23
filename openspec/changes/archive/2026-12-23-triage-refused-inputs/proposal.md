# Proposal: the fuzzer reports the inputs the oracle refuses

## Why

The fuzzer only counted the inputs the oracle records nothing for (bead `gct-vsc.12`). Some are crashes
of GitLab's own code, to which a real GitLab answers its catch-all error. Where the tool gives a normal
answer there, it is wrong, and nothing said so.

## What Changes

- Refused inputs are grouped by reason and place, each group with a minimised input and what the tool
  answers. A crash of GitLab's code that `known.txt` does not list fails the run; a limit of the oracle does not.
- Three crashes the tool answered normally are reported as crashes: a null byte in an include location
  (`INC029`), a null rule of an include (`INC030`), and input `options` that have no size (`INP017`,
  `KEY019`). A null rule of `workflow:rules` is not checked.
- A list in a `spec:include` list, which the tool refused, is flattened as GitLab does.
- `options` of any other type are counted as GitLab counts them: a string of 51 characters is also too many options.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `differential-fuzzing`: refused inputs, and what fails a run.
- `external-includes`: the null byte.
- `include-rules`, `workflow-rules`: the null rule.
- `include-inputs`: the nested list.
- `interpolation`: the `options` of an input.

## Impact

`tools/difffuzz`, `tools/oracle` (the place of an error; three more accepted crashes), `internal/entry`,
`internal/interp`, `internal/include`, `internal/rules`, `internal/diag`. No recorded case changes.
