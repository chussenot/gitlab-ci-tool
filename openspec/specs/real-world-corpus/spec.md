# real-world-corpus Specification

## Purpose

Defines the corpus of real-world CI configurations: the pinned third-party references the
repository holds instead of copies, how they are fetched, what a run of `check` on them asserts
and when it runs (`testdata/corpus/sources.json`, `tools/corpus`, `corpus.yml`).

## Requirements

### Requirement: Sources are pinned references
The corpus SHALL be a manifest giving, for each source, its git URL, a full 40-character commit, the SPDX licence as the source's repository states it, and its entry files. The repository SHALL NOT hold a copy of a file of a source. A manifest that misses one of these SHALL be refused.

#### Scenario: A short commit
- **WHEN** a source's commit is not 40 hexadecimal digits
- **THEN** the run fails before it fetches anything, and names the source

### Requirement: A run fetches the pinned commit outside the repository
`mise run corpus` SHALL fetch each source shallow, by commit, into a cache directory outside the repository, and SHALL verify that the checkout is at the pinned commit. A source that cannot be fetched SHALL fail the run without stopping the other sources.

#### Scenario: A commit the source does not have
- **WHEN** the pinned commit cannot be fetched
- **THEN** its files are counted as failed and the run exits non-zero

### Requirement: A run asserts stability, not validity
The run SHALL run `check` twice on every entry file and SHALL fail on an exit code other than 0, 1 or 2, on a panic or internal error, or when the two runs differ in exit code or output. It SHALL NOT fail only because a file is invalid or not checked. It SHALL print, per source, the files, valid, invalid, not checked, changed and failed.

#### Scenario: A file that needs an unlocked include
- **WHEN** both runs exit 2 with the same output and the manifest records `not-checked`
- **THEN** the file is counted as not checked and does not fail the run

#### Scenario: Two different answers
- **WHEN** one run reports a file valid and the next reports it invalid
- **THEN** the run fails and names the source and the file

### Requirement: The corpus runs nightly, not on pull requests
A scheduled workflow, also started by hand, SHALL run the corpus with read-only permissions, measure `BenchmarkMonorepo` on the fetched GitLab configuration, and keep both outputs as an artifact. No pull request SHALL depend on a third-party host.

#### Scenario: A pull request
- **WHEN** a pull request is opened
- **THEN** the corpus is not fetched

### Requirement: Recorded verdicts hold across versions
The manifest SHALL record each entry file's verdict (`valid`, `invalid`, `not-checked`) and, for an invalid one, its first error's code. A run SHALL fail when either differs, naming the file, expected and got. `-update` SHALL rewrite them from a run without failures.

#### Scenario: A valid file turns invalid
- **WHEN** a file recorded `valid` is reported invalid
- **THEN** the run fails and prints the file, `valid`, and `invalid` with the code
