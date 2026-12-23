## ADDED Requirements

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

## MODIFIED Requirements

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
