# Spec Delta

## ADDED Requirements

### Requirement: --debug-stages prints the cost of each stage
Every configuration command SHALL accept `--debug-stages`. It SHALL print to standard error, in stage order, one line per stage that ran: the stage's name, its wall time and the node count of the tree the stage left, `-` when it left none. `diff` SHALL prefix each line with its side, `a` or `b`. Standard output and the exit code SHALL be the same as without the flag.

#### Scenario: Stages of check
- **WHEN** `check --debug-stages` runs on a valid configuration
- **THEN** standard error holds one line for each of `loaded`, `included`, `extended`, `referenced`, `merged`, `composed`, `normalized` and `logic`, each with a time and a node count

#### Scenario: Standard output is unchanged
- **WHEN** a command runs with and without `--debug-stages`
- **THEN** both runs print the same bytes on standard output and exit with the same code

#### Scenario: Stages that did not run
- **WHEN** `dump --stage included --debug-stages` runs
- **THEN** standard error has lines for `loaded` and `included` only

### Requirement: Loading is timed apart from including
The include stage loads every document, so `--debug-stages` SHALL give `loaded` the time spent loading all documents and `included` the rest of the include stage. The node count of `loaded` SHALL be that of the entry document, which is what `dump --stage loaded` prints.

#### Scenario: A configuration with includes
- **WHEN** `check --debug-stages` runs on an entry that includes a local file
- **THEN** the time of `included` does not contain that of `loaded`, and the node count of `included` counts the included file's values
