# Design: differential fuzzing

## D1. A driver, not `go test -fuzz`

The oracle takes seconds to load GitLab's code and milliseconds per case. `oracle record
--this-ruby DIR` already records a whole directory in one process, so the driver writes a batch of
archives into a temporary directory, runs it once and reads the recordings back. The oracle itself
needs no change. A Ruby crash that no `rescue` of the oracle catches ends the process: the first
archive it neither recorded nor named is the one that crashed, and the rest is recorded again.

## D2. Inputs

An input is a committed case with one repository file changed by one to three mutations (indentation,
quotes, anchors and aliases, tabs, flow collections, document markers, duplicate keys, special
scalars, comments, line edits, byte edits). Input number *n* of seed *s* depends only on *s*, *n* and
the committed cases, not on the batch size or the budget. A count and a duration limit the run; a
duration is checked between batches.

## D3. Comparison and classes

`internal/compat` parses the archive, runs the engine and compares, exactly as the replay does.

| Class | Meaning |
|---|---|
| `accept-differs` | one side says valid, the other invalid |
| `syntax-text` | both report a YAML syntax error at the same place, with another text |
| `syntax-position` | both report a YAML syntax error, at another line or column |
| `error-differs` | both invalid, other errors |
| `value-differs` | errors agree, a value (`merged`, `jobs`, ...) differs |
| `tool-panic` | the engine panicked |
| `not-checked` | the tool claims no answer or part of one: counted by reason, never a finding |
| `oracle-refused` | the oracle could not answer (a gap of the recorder): counted, listed, never a finding |

## D4. Signatures, known divergences, minimising

A finding's signature is its class and its first mismatch with numbers and quoted text removed.
Findings with one signature are one divergence: the smallest is minimised and written, the count is
kept. The minimiser removes lines and whole members (delta debugging) while the signature stays.
Each round tries every candidate of every finding in one oracle process.

A divergence that is understood and not fixed is one line of `tools/difffuzz/known.txt`: the
signature and the reason. It is reported and does not fail the run.

## D5. Exact text

The `yaml_error` policy keeps its checks (exactly one error, a syntax error, same line and column)
and adds the exact comparison of `errors`. Nothing that failed before can pass.
