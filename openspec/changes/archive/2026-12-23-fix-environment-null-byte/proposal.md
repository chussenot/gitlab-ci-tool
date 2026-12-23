# Proposal: a null byte in an environment name crashes GitLab

## Why

A real GitLab 19.7 contradicts the case `variables/environment-expands-to-null-byte` (bead
`gct-vsc.15`): pipeline creation raises `ArgumentError: string contains null byte`, where the recorder
and the tool gave a `config_error`. GitLab binds the expanded name into the query for the scoped
variables (`app/models/concerns/has_environment_scope.rb:47`), and the recorder's stand-in did not quote.

## What Changes

- The recorder raises that error, and records the new outcome `crash`.
- `simulate` gives the outcome `crash`, with exit 1 and `RUL010`, when it is certain that GitLab builds
  the variables of a job with such a name, and `undecided` when that depends on something unknown.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `simulation`: the outcome `crash`, its cause and its exit code.
- `variables`: which blank names are only blank.

## Impact

`internal/simulate`, `internal/vars`, `internal/diag`, `internal/cli`, `internal/compat`,
`internal/invariants`, `tools/oracle`. One recorded case changes.
