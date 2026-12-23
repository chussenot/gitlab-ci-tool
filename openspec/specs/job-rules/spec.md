# job-rules Specification

## Purpose

Defines how a job's `rules` are evaluated (`lib/gitlab/ci/build/rules.rb`, `rules/rule.rb`,
`rules/rule/clause/*.rb`, `lib/gitlab/ci/pipeline/seed/build.rb`).

## Requirements

### Requirement: The first matching rule decides
Rules SHALL be tried in order. A rule matches when all its clauses are true, evaluated in the order the keys are written and stopping at the first false one; a rule with no clause matches. The first match SHALL decide: the job is not created when the rule's `when` is `never`, and otherwise takes the rule's `when`, or the job's own, or `on_success`. No match SHALL drop the job.

#### Scenario: First match wins
- **WHEN** rules are `[{if: $A, when: manual}, {when: always}]` and `A` is set
- **THEN** the job is created with `when: manual` and the record does not evaluate `rules[1]` (fixture `rules/first-match`)

#### Scenario: No match
- **WHEN** the only rule is `{if: $A}` and `A` is not set
- **THEN** the job is not created (fixture `rules/no-match`)

#### Scenario: Clauses are joined by and
- **WHEN** a rule has `if: $A` and `exists: [Dockerfile]`, `A` is set, and there is no `Dockerfile`
- **THEN** the rule does not match and the record shows `if` true and `exists` false (fixture `rules/if-and-exists`)

#### Scenario: when never
- **WHEN** the matching rule is `{if: $A, when: never}`
- **THEN** the job is not created and the record names that rule as matched (fixture `rules/when-never`)

### Requirement: The matching rule changes the job
The matching rule's `start_in`, `allow_failure`, `variables`, `needs` and `interruptible` SHALL replace the job's; `variables` SHALL be merged, the rule winning; `allow_failure` SHALL also clear the job's exit-code criteria. Rules SHALL be evaluated against the job as it was before the change.

#### Scenario: allow_failure of the rule
- **WHEN** a manual job's matching rule has `allow_failure: false`
- **THEN** the job is created with `allow_failure: false` (fixture `rules/allow-failure`)

#### Scenario: Manual by rule
- **WHEN** the matching rule has `when: manual` and nothing sets `allow_failure`
- **THEN** the job is created with `allow_failure: false` (fixture `rules/manual-blocks`)

#### Scenario: Rule variables are not read by later clauses
- **WHEN** a rule has `variables: {X: "1"}` and `if: $X == "1"`, and nothing else sets `X`
- **THEN** the rule does not match (fixture `rules/variables-not-self-visible`)

### Requirement: if reads the job's variables
`if` SHALL be evaluated by the `expressions` spec against the job's variables in the order of the `variables` spec, values not expanded.

#### Scenario: Value holding a reference
- **WHEN** the job has `variables: {A: "$B", B: "x"}` and a rule has `if: $A == "x"`
- **THEN** the clause is false, and the record shows `A` as `$B` (fixture `rules/if-not-expanded`)

### Requirement: changes matches the diff
`changes` SHALL be true when GitLab has no diff, false when the diff is empty, and otherwise true when a changed path matches a pattern under `File.fnmatch?` with `FNM_PATHNAME | FNM_DOTMATCH | FNM_EXTGLOB`. Patterns SHALL be expanded with the job's expanded variables. More than 50 000 comparisons SHALL be true. The record SHALL give the reason when it is not a match, and otherwise the files matched.

#### Scenario: File matched
- **WHEN** `changes: ['src/**/*']` and `src/a/b.rb` changed
- **THEN** the clause is true and the record lists `src/a/b.rb` (fixture `rules/changes-match`)

#### Scenario: Empty diff
- **WHEN** `changed_paths` is `[]`
- **THEN** the clause is false (fixture `rules/changes-empty`)

#### Scenario: Variable in a pattern
- **WHEN** `changes: ['$DIR/*']`, the job has `DIR: src`, and `src/a` changed
- **THEN** the clause is true (fixture `rules/changes-variable`)

### Requirement: compare_to reads another diff
`changes:compare_to` SHALL be expanded and looked up in the context's `diffs`: an array is the diff to match; `null` SHALL raise `rules:changes:compare_to is not a valid ref`; a ref not listed SHALL leave the clause undecided, naming the ref.

#### Scenario: Given diff
- **WHEN** `diffs` is `{"main": ["a"]}` and a rule has `changes: {paths: [a], compare_to: main}`
- **THEN** the clause is true (fixture `rules/compare-to-match`)

#### Scenario: Ref not in the context
- **WHEN** `diffs` does not list `main`
- **THEN** the job is undecided and the record names `diffs["main"]` (golden `simulate-undecided-compare-to`)

### Requirement: A null compare_to is the default branch
A null `compare_to` compares with the default branch, not with the changes of the push. It SHALL be looked up in `diffs` as the ref `project.default_branch` names. When the context gives no `project.default_branch`, or no entry of `diffs` for it, the clause SHALL be undecided and name that fact.

#### Scenario: Null compare_to
- **WHEN** a push to `feature` changed `src/a.go`, `project.default_branch` is `trunk`, `diffs` is `{"trunk": ["docs/index.md"]}`, and a rule has `changes: {paths: ["docs/*"], compare_to: null}`
- **THEN** the clause is true, and one with the path `src/*.go` is false (fixture `rules/compare-to-null`); without the key it is the reverse (fixture `rules/compare-to-left-out`)

#### Scenario: Null compare_to on a new branch
- **WHEN** `changed_paths` is `null`
- **THEN** a rule with `compare_to: null` still reads the diff against the default branch (fixture `rules/compare-to-null-new-branch`)

#### Scenario: Null compare_to on the default branch
- **WHEN** the pipeline is of the default branch, whose entry of `diffs` is `[]`
- **THEN** the clause is false, whatever the push changed (fixture `rules/compare-to-null-default-branch`)

#### Scenario: Null compare_to without the default branch
- **WHEN** a rule has `compare_to: null` and the context gives no `project.default_branch`
- **THEN** the clause is undecided and names `project.default_branch` (`TestUndecided` in `internal/rules`)

### Requirement: exists matches the commit's files
`exists` SHALL be true when a file of the repository matches a pattern, expanded with the job's expanded variables, under the same flags as `changes`; no pattern SHALL be false; more than 50 000 comparisons SHALL be true. `exists:project` SHALL be reported not checked, and the job undecided.

#### Scenario: File exists
- **WHEN** the repository has `Dockerfile` and a rule has `exists: [Dockerfile]`
- **THEN** the clause is true and the record lists the file (fixture `rules/exists-match`)

#### Scenario: Another project
- **WHEN** a rule has `exists: {paths: [a.yml], project: group/lib}`
- **THEN** a `TOOL` diagnostic names `rules:exists:project`, the job is undecided, and `simulate` exits 2 (golden `simulate-exists-project`)

### Requirement: regexp clauses are evaluated only where Ruby and Go agree
`changes:regexp` and `exists:regexp` use Ruby's engine. The tool SHALL evaluate a pattern, after expansion, made only of the constructs design D8 lists, which mean the same in RE2, and SHALL report any other that GitLab does not refuse as not checked, leaving the decision undecided. A pattern longer than 255 characters after expansion SHALL raise GitLab's `rules:changes:regexp is too long (maximum is 255 characters after variable expansion)`, or `rules:exists:regexp …`.

#### Scenario: Portable pattern
- **WHEN** `changes: {regexp: '\.(rb|js)$'}` and `src/a.rb` changed
- **THEN** the clause is true (fixture `rules/changes-regexp`)

#### Scenario: Digits and word characters in a class
- **WHEN** a pattern holds `[\w-]`, `[\d.]` or `[^\w-]`
- **THEN** the clause is decided, `\d` and `\w` matching ASCII only: `^src/[\w-]+\.rb$` matches `src/a-b_1.rb` and not `src/é.rb` (fixture `rules/regexp-class-escape`)

#### Scenario: Class outside the subset
- **WHEN** a pattern holds `[\s]`, `[\W]` or `[\w-.]`
- **THEN** the clause is undecided and a `TOOL` diagnostic names the construct (`TestOutside` in `internal/rubycompat/onigmo`)

#### Scenario: Look-ahead brought by a variable
- **WHEN** a rule has `changes: {regexp: $NOT_DOCS}` and `NOT_DOCS` is `^(?!docs/)`
- **THEN** a `TOOL` diagnostic names the construct, that job is undecided and the others are decided (golden `simulate-regexp-not-checked`)

#### Scenario: Bound with a leading zero
- **WHEN** a pattern holds `y{001}`, a repeat for Ruby and plain text for Go
- **THEN** the clause is undecided (`TestJobRegexp` in `internal/rules`; GitLab repeats: fixture `rules/regexp-zero-bound`)

### Requirement: An unsupported pattern in the configuration stops the simulation
When the pattern as written in the configuration, before expansion, holds a construct outside the subset, the entry stage SHALL report it as not checked, for a job the rules would drop too. The configuration is then not fully analysed, so `simulate` SHALL make no decision for any job and exit 2.

#### Scenario: Look-ahead written in a rule
- **WHEN** one of two jobs has `rules: [{changes: {regexp: '^(?!docs/)'}}]`
- **THEN** a `TOOL` diagnostic names the look-ahead, the outcome is `undecided`, neither job has a decision, and `simulate` exits 2 (golden `simulate-regexp-written`; GitLab evaluates the pattern: fixture `rules/regexp-look-ahead`)

### Requirement: A pattern GitLab refuses on its text is GitLab's error
A subroutine call (`\g`), and a repeat bound above 1000, in a character class too, SHALL give GitLab's error, not a `TOOL` diagnostic: GitLab refuses them on the text of the pattern, before Ruby compiles it. Written in the configuration, the pattern SHALL make it invalid; brought by a variable, it SHALL be a rule that cannot be parsed, with `rules:changes:regexp is invalid: <reason>` or `rules:exists:regexp is invalid: <reason>`.

#### Scenario: Written in the configuration
- **WHEN** job `subroutine` has a rule with a `\g` call in `exists:regexp`
- **THEN** the message is `jobs:subroutine:rules:rule:exists regexp is invalid: uses a subroutine call (\g), which is not allowed` (fixture `keywords/rules-regexp-refused-text`)

#### Scenario: Brought by a variable
- **WHEN** the expanded pattern holds `[{1001}]`
- **THEN** the rule fails with `rules:exists:regexp is invalid: repeats 1001 times, over the 1000 limit: /<pattern>/` (fixture `rules/regexp-refused-expanded`)

### Requirement: A regexp match GitLab could stop or read otherwise is undecided
A clause with a supported pattern SHALL still be reported as not checked, and undecided, when Ruby could need so long that GitLab's limits on time could stop it, as estimated from the pattern and the paths; when a path is not valid UTF-8 or ends in a line break; and when `changes:regexp` has a `compare_to` and a path of that diff is not ASCII, since GitLab matches its bytes. Globs SHALL still match such a diff as text.

#### Scenario: Match that could time out
- **WHEN** a pattern that repeats `a{1,100}` three times is matched with a path of 256 letters `a`
- **THEN** the clause is undecided (no recorded case: the answer depends on the server's speed; `TestRecorded` in `internal/rubycompat/onigmo`)

#### Scenario: Path that is not ASCII in the diff of compare_to
- **WHEN** a rule has `changes: {regexp: '^.t./', compare_to: main}` and `diffs["main"]` holds `été/a`
- **THEN** the clause is undecided and a `TOOL` diagnostic says why (`TestJobRegexp` in `internal/rules`; GitLab's answers: fixture `rules/compare-to-non-ascii-path`)

### Requirement: The first undecided clause ends the decision
When GitLab's evaluation order reaches a clause that reads a fact the context does not give, the decision SHALL be `undecided`; no later clause or rule SHALL be evaluated, and the record SHALL name the clause and the fact. A clause GitLab would not reach SHALL NOT make a decision undecided.

#### Scenario: Not reached
- **WHEN** rules are `[{if: $CI_COMMIT_BRANCH}, {if: $CI_COMMIT_MESSAGE =~ /x/}]`, a branch is pushed, and the message is not given
- **THEN** the job is created by `rules[0]` and the result is complete (golden `simulate-undecided-not-reached`)

#### Scenario: Reached
- **WHEN** the same two rules are in the other order
- **THEN** the job is undecided and the record names `CI_COMMIT_MESSAGE` (golden `simulate-undecided-reached`)
