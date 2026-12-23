# Proposal: a blank string is what GitLab's String#blank? says

## Why

GitLab's Gemfile loads the gem `fast_blank` after Rails, so `String#blank?` is true for ASCII white
space and null bytes only (bead `gct-vsc.15`). The tool used Unicode white space in ten places, so it
called a no-break space blank and a null byte present: valid configurations were refused, and others accepted.

## What Changes

- Every place that mirrors `blank?`, `present?` or `presence` on a string uses `rstr.Blank`: documents,
  included files, entries, tags, variable `options`, `!reference` messages, masking, pipeline variable
  keys, expressions and the expanded environment name.
- The scan of an input's `default` for the inputs it reads strips as `String#strip` does.
- The fuzzer writes a no-break space as a value.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `entry-framework`: which strings are blank for a validation.
- `expressions`: which strings are false.
- `yaml-loading`: which documents and files are blank.
- `variables`: a blank environment name.

## Impact

`internal/yamlx`, `internal/source`, `internal/vars`, `internal/reference`, `internal/entry`,
`internal/evalctx`, `internal/expr`, `internal/interp`, `tools/difffuzz`. No recorded case changes.
