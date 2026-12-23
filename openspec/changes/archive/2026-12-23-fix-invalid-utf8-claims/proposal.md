# Proposal: say why a file that is not valid UTF-8 is not checked

## Why

The compatibility page and `yaml-loading` said that GitLab answers HTTP 500 for a file that is not
valid UTF-8 (bead `gct-vsc.14`). GitLab converts a repository file first, from an encoding the ICU
library guesses (`Gitlab::EncodingHelper#encode!`). The tool cannot reproduce the guess without a new
dependency, so it keeps answering "not checked" (`YAML010`). `entry-framework` named two of the nine
crash codes, and the scenario of a `!reference` merge value named the wrong code.

## What Changes

- The specs, the diagnostic's text and the pages give the real reason. The tool's answers do not change.
- A test holds the answer for the entry file and for local, project, component and remote includes;
  another holds that the bundled templates are valid UTF-8.
- `entry-framework` lists the crash codes that exist.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `yaml-loading`: a file that is not valid UTF-8 is not checked; the code of a `!reference` merge value.
- `entry-framework`: the crash codes.

## Impact

`internal/diag` (a description), `internal/engine` and `internal/source` (tests), `docs/`. No recorded
case: the oracle does not run the conversion.
