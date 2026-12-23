# Spec Delta

## MODIFIED Requirements

### Requirement: changes is true without diff information
`changes` SHALL be true when GitLab has no diff information, and otherwise SHALL match its globs against the context's changed paths with the same `File.fnmatch?` flags. Without a `pipeline` in the context, absent changed paths mean no diff; with one, the `evaluation-context` spec says whether they mean "no diff" or "not known", and "not known" SHALL leave the include undecided. `compare_to` SHALL be read from the context's `diffs` and `regexp` evaluated as the `job-rules` spec says.

#### Scenario: No diff information
- **WHEN** no context gives changed paths and a rule has `changes: [src/**/*]`
- **THEN** the rule matches (fixture `include-forms/rules-changes-no-diff`)

#### Scenario: compare_to given
- **WHEN** a rule has `changes: {paths: [a], compare_to: main}` and the context gives `"diffs": {"main": ["a"]}`
- **THEN** the rule matches (golden `includes-compare-to`)

#### Scenario: compare_to
- **WHEN** the context does not list `main` in `diffs`
- **THEN** a diagnostic names `diffs["main"]` and the result is incomplete

#### Scenario: Null compare_to
- **WHEN** a rule has `compare_to: null` and the context gives the diff against the default branch
- **THEN** that diff is matched, not the changes of the push (fixture `include-forms/rules-changes-compare-to-null`)

### Requirement: exists matches the includer's repository tree with File.fnmatch
`exists` SHALL match its globs, variables expanded and unknown ones kept, against the files of the current include context's project at its SHA (the working tree at the root, a locked `project-tree` otherwise) with Ruby's `File.fnmatch?` and `FNM_PATHNAME | FNM_DOTMATCH | FNM_EXTGLOB`, and evaluate `exists:regexp`, which uses Ruby's engine, as the `job-rules` spec says. More than 50 000 comparisons SHALL count as a match; no project in the context SHALL be false.

#### Scenario: File present
- **WHEN** the working tree has `Dockerfile` and an include has `rules: [{exists: [Dockerfile]}]`
- **THEN** the file is included (fixture `include-forms/rules-exists-present`)

#### Scenario: Extended glob
- **WHEN** a rule has `exists: ['**/*.{rb,yaml}']` and the tree holds `ci/a.yaml`
- **THEN** the rule matches (fixture `include-forms/rules-exists-braces`)

#### Scenario: Inside a remote file
- **WHEN** a locked remote file includes with `rules: [{exists: [Dockerfile]}]`
- **THEN** the rule does not match (fixture `include-forms/rules-exists-in-remote`)

## ADDED Requirements

### Requirement: compare_to is evaluated in lint mode
CI Lint evaluates `changes:compare_to` at the commit it reads. In `--mode lint` too, `compare_to` SHALL be read from the context's `diffs`, a ref not listed leaving the include undecided, while `changed_paths` SHALL be ignored.

#### Scenario: compare_to in lint mode
- **WHEN** `--mode lint` reads a rule with `compare_to: develop` and `diffs` gives `develop` as `["src/a.rb"]`
- **THEN** only that diff is matched (fixture `include-forms/rules-changes-compare-to-lint`)

#### Scenario: Unresolved ref in lint mode
- **WHEN** `--mode lint` reads `compare_to: no-such-branch` and the ref does not resolve
- **THEN** the error is `include:rules:changes:compare_to is not a valid ref` (fixture `include-forms/rules-changes-compare-to-lint-invalid`)
