# Proposal: give GitLab's text of an error that holds simple markup

## Why

GitLab passes the error of a pipeline through its HTML sanitizer. The tool gave no `message` for 12 of the
50 messages whose answer a GitLab 19.7.0-ee recorded (bead `gct-3vcz`): character references, and tags
other than a bare `<b>` or `<i>`.

## What Changes

- Every tag without attributes is dropped, whatever its name and case, self-closed or cut by the end of
  the text, but for those that change how the parser reads what follows (`<html>`, `<body>`, `<script>`
  and others).
- `&amp;`, `&lt;`, `&gt;`, `&quot;` and the number of a printable ASCII character are read as the character;
  a name that is no entity stays text.

Any other markup (an attribute, a comment, `&copy;`) stays not reproduced: `message` is null.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `simulation`: what the sanitizer drops and reads in `message`.

## Impact

`internal/sanitize`, which `check` and `simulate` share. No recorded case changes.
