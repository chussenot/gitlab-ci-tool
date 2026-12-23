# differential-fuzzing Specification

## Purpose

Defines the differential fuzzer: which inputs it makes, how it compares the tool's answer with the
tier-1 oracle's, and what a run leaves behind.

## Requirements

### Requirement: Inputs are mutated cases and reproducible
The fuzzer SHALL make each input from a case under `testdata/compat/` by mutating one repository file. Input *n* of a seed number SHALL depend only on the seed number, *n* and the committed cases.

#### Scenario: Same seed twice
- **WHEN** the fuzzer runs twice with the same seed number and different batch sizes
- **THEN** input *n* is byte-identical in both runs

### Requirement: A run has a fixed budget
The fuzzer SHALL stop after a given number of inputs or a given duration, whichever comes first, and SHALL say how many inputs it compared and how long it took.

#### Scenario: Count reached
- **WHEN** the fuzzer runs with a count of 100
- **THEN** it makes exactly 100 inputs

### Requirement: Inputs are recorded in batches
The fuzzer SHALL give the oracle a batch of inputs per process, never one process per input. An input that ends the oracle's process SHALL be counted as refused, and the other inputs of its batch SHALL still be compared.

#### Scenario: One input crashes the oracle
- **WHEN** the oracle's process dies on the third of ten inputs
- **THEN** nine inputs are compared and one is counted as refused by the oracle

### Requirement: Comparison is the replay's
The fuzzer SHALL compare an input as the compatibility runner compares a case. What the tool reports as not checked or undecided SHALL be counted by reason and SHALL NOT be a finding. A mismatch on any field the tool claims SHALL be a finding, with a class.

#### Scenario: Tool says valid, GitLab does not
- **WHEN** the tool claims an input is valid and the oracle records an error
- **THEN** the finding has class `accept-differs`

#### Scenario: Tool says not checked
- **WHEN** the tool reports an unsupported feature for an input and no claimed field differs
- **THEN** the input is counted under that feature and there is no finding

### Requirement: Findings are minimised cases a person can read
Findings with the same signature SHALL be reported once, with their count. For each, the fuzzer SHALL write a minimised archive holding the oracle's recording, and a text file with the class, the difference, the tool's answer, the oracle's answer, the seed number and the input number.

#### Scenario: Minimised finding
- **WHEN** an input of 40 lines differs because of two of them
- **THEN** the written archive holds those lines and no line whose removal keeps the difference

### Requirement: Unknown divergences fail the run
The fuzzer SHALL exit 1 when the signature of a divergence or of a `gitlab-crash` group is not listed, with a reason, in `tools/difffuzz/known.txt`, and 0 when there is none. A listed one SHALL still be reported. A group of class `refused` SHALL NOT change the exit status.

#### Scenario: Known divergence
- **WHEN** every finding of a run is listed
- **THEN** the run exits 0 and the summary names each with its reason

#### Scenario: Unknown crash of GitLab
- **WHEN** a run has no divergence and one `gitlab-crash` group that is not listed
- **THEN** the run exits 1

#### Scenario: Only limits of the oracle
- **WHEN** a run has no divergence and its only groups have class `refused`
- **THEN** the run exits 0

### Requirement: The nightly run publishes and changes nothing
A scheduled workflow SHALL run the fuzzer with a new seed number for a fixed budget, upload the findings as an artifact and fail on an unknown divergence. It SHALL NOT push commits or open issues.

#### Scenario: Nightly divergence
- **WHEN** the nightly run finds an unknown divergence
- **THEN** the job fails and its artifact holds the minimised case

### Requirement: Refused inputs are grouped by cause
An input the oracle records nothing for SHALL be reported in a group named by the exception's class, its message without volatile parts, and the first line of GitLab or of the oracle in its backtrace. The group SHALL have class `gitlab-crash` when that line is GitLab's, and `refused` otherwise. Its name SHALL then say whether the tool answers the input. Each group SHALL be written with its count and a minimised input.

#### Scenario: GitLab crashes where the tool answers
- **WHEN** GitLab's code raises an exception the recorder does not accept, and the tool says the input is valid
- **THEN** the input is in a group of class `gitlab-crash` whose name gives the exception, the file and line, and `the tool answers normally`

#### Scenario: The oracle does not model the input
- **WHEN** the oracle refuses a remote URL the case does not declare
- **THEN** the input is in a group of class `refused`

### Requirement: Two refusals are not crashes to look at
Input that is not valid UTF-8 SHALL be one group of class `refused`: GitLab converts a file before it reads it. A crash in mode `lint` that the recorder accepts in mode `pipeline` SHALL have class `refused` too, unless the tool answers the input.

#### Scenario: A crash both sides know
- **WHEN** the oracle crashes on a `release` that is a string in mode `lint`, and the tool says it does not check it
- **THEN** the input is in a group of class `refused`
