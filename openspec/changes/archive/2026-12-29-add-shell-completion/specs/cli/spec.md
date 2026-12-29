# Spec Delta

## ADDED Requirements

### Requirement: completion prints a shell completion script
`completion bash|zsh|fish` SHALL print to standard output a script that makes that shell complete every command, the flags each command accepts, the values of `--mode`, `--format` and `dump --stage`, and a file or a directory where a flag or an argument is one. It SHALL read no file. No shell, an unknown shell or more than one SHALL be a usage error.

#### Scenario: Stage values in bash
- **WHEN** the script of `completion bash` is loaded and `gitlab-ci-tool dump --stage inc` is completed
- **THEN** bash proposes `included`

#### Scenario: Every command and flag
- **WHEN** a command is added, or a flag listed for a command it does not accept
- **THEN** the test of the completion table fails

#### Scenario: Unknown shell
- **WHEN** `completion tcsh` runs
- **THEN** the tool names the three shells on standard error and exits 3
