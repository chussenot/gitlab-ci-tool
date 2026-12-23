# diagnostics Specification

## Purpose

Defines what the tool reports about a configuration: a GitLab view that is exactly what
GitLab would report and is the only thing compared with GitLab, an extended view with
everything else the tool can tell, stable codes, honest uncertainty, and explicit reporting
of features the tool does not implement.

## Requirements

### Requirement: A diagnostic carries code, severity, messages and location
Each diagnostic SHALL carry a code, a severity (`error`, `warning`, `info`), the stage that produced it, the tool's message, GitLab's exact message when GitLab reports this condition, whether it is in the GitLab view, whether it is certain, the path, the source span when known, related locations and the derivation of the offending value.

#### Scenario: Unknown extends base
- **WHEN** `job` extends `.missing`
- **THEN** the diagnostic has an `EXT` code, severity `error`, GitLab's message ``job: unknown keys in `extends` (.missing)``, the span of `.missing`, and is in the GitLab view

### Requirement: Codes are stable stage mnemonics with three digits
A code SHALL be a mnemonic (`YAML`, `SRC`, `INP`, `INC`, `EXT`, `REF`, `KEY`, `NRM`, `LOG`, `LINT`, `TOOL`) followed by three digits. A code SHALL never be reused or renumbered; a retired code SHALL stay reserved. The reference page of codes SHALL be generated from the registry.

#### Scenario: Duplicate code added
- **WHEN** a change registers a code already in the registry
- **THEN** the registry test fails

#### Scenario: Reference page out of date
- **WHEN** the registry changes and the generated reference page is not regenerated
- **THEN** CI fails

### Requirement: The GitLab view holds what GitLab would report, in GitLab's order
The GitLab view SHALL hold exactly the diagnostics GitLab would report, with GitLab's message text, in GitLab's evaluation order. Stages 1 to 4 SHALL contribute at most one error in total: the first fatal error, after which GitLab stops.

#### Scenario: Include error then extends error
- **WHEN** an include is missing and a job extends an unknown base
- **THEN** the GitLab view holds only the include error, and the extends error is in the extended view

### Requirement: A crash of GitLab is its only error
Where GitLab raises a Ruby error that nothing rescues, the GitLab view in `pipeline` mode SHALL hold the catch-all error alone, `Undefined error (<correlation id>)` with 26 zeros as the id, and the extended view SHALL say that GitLab crashes and name the Ruby error. In `lint` mode, and where the crash is not certain, it SHALL be a `TOOL001` diagnostic. In `lint` mode, where the CI Lint returns no result, a certain crash SHALL leave the GitLab view empty.

#### Scenario: Tags of two encodings
- **WHEN** a job has `tags: [!!binary "w6k=", é]` and another job has an invalid `when`
- **THEN** the GitLab view holds the catch-all error alone, the extended view names `Encoding::CompatibilityError`, and `check` exits 1; with `--mode lint` it exits 2 (fixture `keywords/binary-tags-raise`)

#### Scenario: Lint mode, an error beside a crash
- **WHEN** an include of `b.yml`, which does not exist, is beside one on whose inputs GitLab crashes, and `check --mode lint` runs
- **THEN** the GitLab view holds no message, the extended view holds both, and `check` exits 2

#### Scenario: Array input of two encodings
- **WHEN** an array input with `options: [a]` is given `[!!binary "w6k=", ü]`
- **THEN** `check` exits 1 with the catch-all error alone, and with `--mode lint` it exits 2 (fixture `inputs/binary-array-options-raises`)

#### Scenario: Error of an included file named in another encoding
- **WHEN** `é.yml` has an input with `options: [a]` and an include gives it `!!binary "w6k="`
- **THEN** `check` exits 1 with the catch-all error alone, and with `--mode lint` it exits 2 (fixture `yaml/binary-input-utf8-location-raises`)

#### Scenario: Input errors of two encodings
- **WHEN** two inputs with `options: [a]` are given `!!binary "w6k="` and `é`
- **THEN** `check` exits 1 with the catch-all error alone, and with `--mode lint` it exits 2 (fixture `inputs/binary-and-utf8-errors-raise`)

### Requirement: A message the CI Lint cannot write leaves its view empty
In `lint` mode, when an error of the GitLab view or one of its first 25 warnings is not valid UTF-8, the GitLab view SHALL be empty and a `TOOL001` diagnostic SHALL say that the CI Lint answers HTTP 500, because its answer is JSON. In `pipeline` mode the message SHALL be reported with its bytes as they are.

#### Scenario: Need that is not UTF-8
- **WHEN** a job has `needs: [!!binary "//5B"]`
- **THEN** `check --mode lint` exits 2 with nothing in the GitLab view, and `--mode pipeline` exits 1 with the undefined need

### Requirement: Jobs the CI Lint cannot write are not checked
When a job of `check --format gitlab` holds a `!!binary` string that is not valid UTF-8, the command SHALL exit 2 with a `TOOL001` diagnostic and no `jobs`, and in `lint` mode an empty GitLab view. The other formats of `check` SHALL not change.

#### Scenario: Script that is not UTF-8
- **WHEN** a job has `script: !!binary "//5B"`
- **THEN** `check --format gitlab` exits 2 and lists the job under `not_checked`, and `check` exits 0

### Requirement: The extended view adds what GitLab hides
The extended view SHALL hold every diagnostic, including those found after GitLab would have stopped, with the tool's message, original case, sequence indexes, source positions, the include chain and related definitions, de-duplicated.

#### Scenario: Error in a nested include
- **WHEN** a syntax error is in `b.yml`, included by `a.yml`, included by the entry
- **THEN** the extended-view diagnostic shows the position in `b.yml` and the chain entry → `a.yml` → `b.yml`

### Requirement: Recovery continues after a fatal error
After a fatal error in stages 1 to 4, the tool SHALL apply the narrowest recovery (skip the failing include, drop the broken `extends` edge, replace a failed reference with null), continue, and mark every later diagnostic as not in the GitLab view. A document that fails to load SHALL contribute nothing.

#### Scenario: Error found after recovery
- **WHEN** a missing include is followed by a circular `extends`
- **THEN** both are reported, and only the include error is in the GitLab view

### Requirement: Diagnostics after an unsupported point are uncertain
A diagnostic SHALL be marked not certain when, in GitLab's processing order, an unsupported feature or a missing source precedes it, because GitLab might have stopped there with another error.

#### Scenario: Unsupported include before an extends error
- **WHEN** the entry includes a `remote:` file and a job extends an unknown base
- **THEN** the extends error is reported with `Certain` false

#### Scenario: Error before the unsupported point
- **WHEN** a YAML syntax error in the entry precedes any unsupported feature
- **THEN** the error is certain

### Requirement: A missing source makes the result incomplete
A local file that cannot be read for a reason other than its absence (permission, escaping path) SHALL produce a `SRC` diagnostic and make the result incomplete; an absent file SHALL produce GitLab's include error.

#### Scenario: Unreadable file
- **WHEN** an included file exists but cannot be read
- **THEN** a `SRC` diagnostic is reported and the result is incomplete

### Requirement: Features outside the tool's scope produce TOOL diagnostics
When the tool meets a feature outside its scope, it SHALL emit a `TOOL` diagnostic naming the feature and its position, mark the result incomplete, and never approximate the feature's effect. An internal error SHALL also be a `TOOL` diagnostic. A source the tool cannot read, an external include missing from the lockfile among them, SHALL be a `SRC` diagnostic instead.

#### Scenario: Expression construct not implemented
- **WHEN** an `include:rules:if` uses an expression construct `internal/expr` does not implement
- **THEN** a `TOOL` diagnostic names the construct and its position, and the result is incomplete

#### Scenario: Internal error
- **WHEN** the tool meets a case GitLab answers with a server error, such as a panic in a stage
- **THEN** a `TOOL` internal-error diagnostic is reported and the result is incomplete

### Requirement: Simulation errors have RUL codes
Each condition GitLab reports while evaluating rules or seeding jobs SHALL have its own `RUL` code, stage `simulate`, with GitLab's exact message: a rule that cannot be parsed, a missing need, a need on a job whose rules could not be parsed, too many needs, a variable expansion error, and a null byte in a variable. A pipeline or job left out by rules SHALL NOT be a diagnostic.

#### Scenario: Missing need
- **WHEN** a created job needs a job that is not created
- **THEN** the GitLab view holds one `RUL` error with GitLab's message, at the position of the need, with the decision that dropped the other job as related information (golden `simulate-needs-missing`)

### Requirement: A simulation error without a known GitLab text says so
GitLab shows one text for all the errors of a pipeline. When the plan does not know that text (its `message` is null; `simulation` spec), the diagnostic of a certain simulation error SHALL have a null `gitlab_message`, while `reported` and `certain` SHALL stay true; its own message SHALL be the error's.

#### Scenario: Certain error beside an undecided job
- **WHEN** a created job needs a job that is not created, and another job is undecided
- **THEN** the diagnostic has the text of the missing need, `gitlab_message` null, and `reported` and `certain` true (golden `simulate-errors-beside-undecided-json`)

### Requirement: A fact the context does not give has its own code
A decision left undecided because the context lacks a fact SHALL be reported with one `RUL` warning of the extended view, marked *incomplete*, naming each missing fact once, what read it, and the context field that gives it. It SHALL be distinct from `TOOL001`, which means that the tool lacks the feature.

#### Scenario: One fact, two jobs
- **WHEN** two jobs read `$CI_COMMIT_MESSAGE` and the context does not give it
- **THEN** one diagnostic names `CI_COMMIT_MESSAGE` and both positions, and the result is incomplete (golden `simulate-undecided-two-jobs`)
