# Proposal: decide the binary input values GitLab's JSON parser reads

## Why

Four shapes of a `!!binary` input value were reported as not checked (bead `gct-x2mq`), although GitLab's
answer follows from its JSON parser, Oj, and is the same on both Rubies of the pin.

## What Changes

- A `!!binary` string of non-ASCII JSON is parsed: what it holds is text.
- An array with an ASCII `!!binary` item beside `.nan` or an infinity is parsed; beside a symbol it is kept.
- A text with a form feed around its value, or a null byte after it, is parsed; one with anything else
  after its value, or a control character before it, is not JSON.
- The default of a job's input is decided by the same rules, as a value of `spec:inputs` is.

A number with leading zeros, a `+` or a final point, a comment before the value, `NaN` as the whole text,
and JSON that is not valid UTF-8 stay not checked.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `interpolation`: which texts the coercion of an input value reads as JSON.

## Impact

`internal/inputs`. No recorded case changes.
