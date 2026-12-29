# Proposal: shell completion

## Why

The tool has thirteen commands and some twenty flags, several with a closed list of values
(`--stage`, `--format`, `--mode`). A shell that does not know them makes the user read
`help` for each.

## What Changes

- **`completion bash|zsh|fish`** prints the completion script of that shell: the commands,
  the flags of each command, the values of the flags that have a closed list, and files or
  directories where a flag or an argument is one.
- **`mise run install`** also installs the three scripts where the system directory of the
  shell exists.

## Out of scope

Completing a value read from the configuration (a job name after `--job`, a path after
`explain`): it would run the engine on every key press. PowerShell.
