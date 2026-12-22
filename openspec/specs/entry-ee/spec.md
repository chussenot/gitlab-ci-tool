# entry-ee Specification

## Purpose

Defines the EE-only job keywords at stage 6: `secrets` with its providers, `identity` and
`dast_configuration`. EE code is under the EE licence: no text, message or example from GitLab's
`ee/` (or `doc/`) directory is copied into the repository, and this behaviour is established
from the EE oracle's recorded output only (decision `gct-czm`, spike `gct-1xd`).

## Requirements

### Requirement: EE behaviour comes from recordings only
Every requirement of this capability SHALL be pinned by cases recorded with the EE oracle (`edition: ee` in their stamp), with inputs written by hand or mined from `spec/` and `lib/` outside `ee/`. A message the tool prints for an EE keyword SHALL be the recorded message, byte for byte; a behaviour no recording covers SHALL be a `TOOL` diagnostic, never inferred.

#### Scenario: Unrecorded provider option
- **WHEN** a `secrets` entry uses a provider shape no recorded case covers
- **THEN** the tool reports a `TOOL` diagnostic for it and `check` exits 2

### Requirement: secrets is a hash of secrets, each with exactly one provider
A job's `secrets` SHALL be validated as the recordings show: a hash of named secrets, each naming exactly one provider among those the EE pin accepts (`vault`, `azure_key_vault`, `gcp_secret_manager`, `gitlab_secrets_manager`, `aws_secrets_manager`), with the provider's own shape, and the optional `file` and `token`. The composed value of each secret SHALL equal the recorded `Config#jobs` value, key order and null members included.

#### Scenario: Two providers
- **WHEN** a secret names both `vault` and `azure_key_vault`
- **THEN** the GitLab view holds the recorded error for that secret, and nothing else for it

#### Scenario: Vault string shorthand
- **WHEN** a secret is `{vault: production/db/password@ops}`
- **THEN** the composed value equals the recorded one, engine and path included

### Requirement: identity and dast_configuration are checked as recorded
`identity` and `dast_configuration` SHALL be validated and composed as the recordings show, and the slice-2 `TOOL` diagnostics for them SHALL go once their cases are recorded. The stage-8 check of `identity` is in the `logical-validation` spec.

#### Scenario: Unknown identity
- **WHEN** job `a` has `identity: aws`
- **THEN** the GitLab view holds the recorded error

### Requirement: The EE keywords follow the pinned edition
The tool SHALL check the EE keywords as the pinned edition (`ee` in `gitlab-pin.yaml`) does. No CE profile is offered, so CE behaviour of these keywords is not claimed.

#### Scenario: EE pin
- **WHEN** job `a` has `secrets:` and the pin's edition is `ee`
- **THEN** the result equals the EE recording
