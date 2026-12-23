# include-rules Specification

## Purpose

Defines `include:rules` and the expansion of variables in include locations, the two steps of
`External::Mapper` that read server-side facts (`mapper/{normalizer,filter,variables_expander}.rb`,
`external/rules.rb`, `lib/gitlab/ci/build/rules/rule/clause/{if,exists,changes}.rb`,
`lib/expand_variables.rb`; [research/includes.md §2,
§4.1](../../../docs/explanation/research/includes.md),
[research/rules-expressions-variables.md §2, §3.5,
§4.4](../../../docs/explanation/research/rules-expressions-variables.md)). The facts come
from the `--context` file (`evaluation-context` spec); expressions are evaluated by
`internal/expr` as far as these cases need.

## Requirements

### Requirement: include:rules are validated when the include list is mapped
`include:rules` SHALL be an array of rules allowing only `if`, `exists`, `when` and `changes`, with `when` one of `never` and `always`; `exists` and `changes` SHALL accept the forms of the job `exists` and `changes` entries (the 50-path limit of `exists` does not apply). An invalid rules entry SHALL stop processing with `include:` followed by the first entry error, downcased as the entry framework does. The slice-1 `TOOL` for `include:rules` SHALL be removed.

#### Scenario: Unknown rule key
- **WHEN** an include has `rules: [{invalid: x}]`
- **THEN** the GitLab view holds one error that starts with `include:` and names the unknown key `invalid` (fixture `include-forms/rules-unknown-key`)

#### Scenario: Invalid when
- **WHEN** an include has `rules: [{when: on_success}]`
- **THEN** the GitLab view holds one error that starts with `include:` and names `when` (fixture `include-forms/rules-when-on-success`)

### Requirement: The first matching rule decides whether an include is kept
An include without `rules` SHALL be kept. Otherwise the first rule whose clauses all match SHALL decide: kept unless its `when` is `never`; no matching rule SHALL drop the include. Rules SHALL be evaluated before wildcard and `file:` expansion and before variable expansion of the location. A dropped include SHALL appear in the include graph as a skipped edge with the rule that decided it, and SHALL not count toward `ci_max_includes`.

#### Scenario: Kept by if
- **WHEN** the context sets `CI_COMMIT_BRANCH=main` and an include has `rules: [{if: $CI_COMMIT_BRANCH == "main"}]`
- **THEN** the file is included (fixture `include-forms/rules-if-true`)

#### Scenario: Dropped by when never
- **WHEN** the first matching rule has `when: never`
- **THEN** the file is not included and `includes` shows the edge as skipped by `rules[0]` (fixture `include-forms/rules-when-never`, golden `includes-skipped-by-rule`)

#### Scenario: No rule matches
- **WHEN** no rule's clauses match
- **THEN** the file is not included (fixture `include-forms/rules-no-match-skips`)

### Requirement: When every include of a list is dropped, the include key survives
If rules drop every location of a non-empty include list, the file's content SHALL be returned with its `include:` key, as for a list that resolved to nothing, and the run SHALL record that includes were fully filtered by rules.

#### Scenario: All filtered at the top level
- **WHEN** the entry's only include is dropped by its rules
- **THEN** the merged result still has the `include` key and the root `include` entry is validated (fixture `include-forms/rules-all-filtered`)

### Requirement: if is evaluated with the include context's variables
A rule's `if` SHALL be evaluated by the CI expression language, with Ruby truthiness and RE2 regular expressions, against the raw variables of the current include context: the context file's variables at the top level and in `local`, `project` and `component` subtrees, none in `remote` and `template` subtrees. An unset variable SHALL be null; a parse error SHALL stop processing with `include:<message>`.

#### Scenario: Unset variable
- **WHEN** no context is given and an include has `rules: [{if: $DEPLOY}]`
- **THEN** the include is dropped and the extended view holds one `info` diagnostic listing `DEPLOY` as unset (fixture `include-forms/rules-if-undefined-variable`)

#### Scenario: Regex match
- **WHEN** the context sets `CI_COMMIT_TAG=v1.2` and a rule has `if: $CI_COMMIT_TAG =~ /^v\d+/`
- **THEN** the include is kept (fixture `include-forms/rules-if-regex`)

#### Scenario: Syntax error
- **WHEN** a rule has `if: $A ==`
- **THEN** the GitLab view holds one error starting with `include:` (fixture `include-forms/rules-if-invalid-expression`)

### Requirement: Expression constructs not implemented are reported
An expression construct `internal/expr` does not implement SHALL give a `TOOL` diagnostic naming it and its position; the include SHALL be neither kept nor dropped on a guess, and the result SHALL be incomplete.

#### Scenario: Construct not implemented
- **WHEN** a rule's `if` uses a construct the tool does not implement
- **THEN** a `TOOL` diagnostic names it and `check` exits 2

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

### Requirement: exists can read another project's locked tree
`exists: {project:, ref:}` SHALL read the locked `project-tree` entry of that project and ref; a tree not in the lock SHALL be a `SRC` diagnostic and an incomplete result, and a recorded failure SHALL give GitLab's `rules:exists:project` or `rules:exists:ref` message.

#### Scenario: Tree not locked
- **WHEN** a rule has `exists: {paths: [a.yml], project: group/lib}` and no tree of `group/lib` is locked
- **THEN** a `SRC` diagnostic names the tree and `check` exits 2 (no recorded case: the lockfile is the tool's own, the oracle has none)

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

### Requirement: Variables in locations are expanded as GitLab's two expanders do
A string include SHALL be expanded before it is classified as remote or local. After rules and wildcard expansion, each top-level string value of a hash include, and each string item of a top-level array value, SHALL be expanded; `inputs` and `rules` SHALL NOT. A wildcard in a hash-form `local:` is therefore searched before expansion. The slice-1 `TOOL` for variables in locations SHALL be removed.

#### Scenario: Variable in a local path
- **WHEN** the context sets `DIR=ci` and the entry includes `{local: '$DIR/a.yml'}`
- **THEN** `ci/a.yml` is included and the edge records `$DIR/a.yml` and `ci/a.yml` (fixture `include-forms/variables-local`)

#### Scenario: Unknown variable
- **WHEN** the entry includes `$NOPE/a.yml` with no such variable
- **THEN** the location expands to `/a.yml`, its leading slash is removed, and the GitLab view holds ``Local file `a.yml` does not exist!`` (golden `includes-no-context`)

#### Scenario: Hash-form wildcard with a variable
- **WHEN** the context sets `DIR=ci` and the entry includes `{local: '$DIR/*.yml'}`
- **THEN** nothing is included, as in GitLab (fixture `include-forms/variables-in-wildcard`)

### Requirement: Location expansion follows ExpandVariables.expand
Expansion SHALL support `$VAR`, `${VAR}` and `%VAR%`, replace an unknown variable by the empty string, use raw values in a single pass, and expand a file-type variable to its content, so a string include is expanded twice. The include edge SHALL record the location as written and as expanded, with the variables used.

#### Scenario: Expanded location on the edge
- **WHEN** `includes --format json` runs on an entry including `$DIR/a.yml` with `DIR=ci`
- **THEN** the edge holds `$DIR/a.yml`, `ci/a.yml` and the variable `DIR` with its origin (golden `includes-expanded-location`)

### Requirement: Masked variables never appear in any form
The value of a variable the context marks `masked` SHALL appear in no output and no file the tool writes, in any form derived from it. An external include (remote, project, component, or a local file of another project) any field of which was expanded from a masked variable SHALL NOT be requested nor locked; it SHALL be reported not checked (`TOOL001`, feature `include.masked-variable`), named as written.

#### Scenario: Masked token in a remote URL
- **WHEN** a masked variable `TOKEN` is used in a remote, project and component location, beside a remote include that uses none
- **THEN** `check`, `lock` and `lock --allow-network` exit 2 with `TOOL001` naming `$TOKEN` as written, no request is sent for them, the lockfile holds only the other include, and no output or file holds the value (golden `lock-variables-masked`: the compat format has no masked variables)

### Requirement: A local include built from a masked variable shows its masked expansion
Every string shown for a local include expanded from a masked variable SHALL be derived from the location expanded with the masked value in GitLab's `MaskSecret` form (`[MASKED]` followed by `x` up to the value's byte length), with the same normalisations as the real location. Identity checks (cycles, repeats, `where-used`) SHALL compare the real locations.

#### Scenario: Masked local path with a leading slash
- **WHEN** a masked `TOKEN` of `/ci/sEcretName.yml` is the location of a local include that does not exist
- **THEN** the GitLab view holds ``Local file `[MASKED]xxxxxxxxxx` does not exist!`` and no output holds `ci/sEcretName.yml`

#### Scenario: Two masked values of one length
- **WHEN** a local include `$A.yml` includes `$B.yml`, `A` and `B` masked values of the same length naming different files
- **THEN** no `LINT006` or `LINT007` is reported and `where-used` finds the first file by its path

### Requirement: compare_to is evaluated in lint mode
CI Lint evaluates `changes:compare_to` at the commit it reads. In `--mode lint` too, `compare_to` SHALL be read from the context's `diffs`, a ref not listed leaving the include undecided, while `changed_paths` SHALL be ignored.

#### Scenario: compare_to in lint mode
- **WHEN** `--mode lint` reads a rule with `compare_to: develop` and `diffs` gives `develop` as `["src/a.rb"]`
- **THEN** only that diff is matched (fixture `include-forms/rules-changes-compare-to-lint`)

#### Scenario: Unresolved ref in lint mode
- **WHEN** `--mode lint` reads `compare_to: no-such-branch` and the ref does not resolve
- **THEN** the error is `include:rules:changes:compare_to is not a valid ref` (fixture `include-forms/rules-changes-compare-to-lint-invalid`)

### Requirement: A null rule is a crash of GitLab
A null item in the `rules` of an include, which GitLab's validation accepts, SHALL be reported as a crash of GitLab (`INC030`) in `pipeline` mode, and as not checked (`TOOL001`, `include.rules`) in `lint` mode, even when a rule before it matches. An error in the rules of the same or an earlier include SHALL be reported instead.

#### Scenario: Null rule after a match
- **WHEN** an include has `rules: [{when: never}, null]`
- **THEN** in `pipeline` mode the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `include-forms/rules-null-rule-after-match-raises`)
