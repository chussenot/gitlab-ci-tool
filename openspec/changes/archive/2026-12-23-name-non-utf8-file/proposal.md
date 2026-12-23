## Why

`YAML010` named neither the file nor the position: with several includes the user could not tell which file was bad (bead `gct-vsc.19`).

## What Changes

- `YAML010` names the file and gives the byte offset of the first invalid sequence, with its position.

## Capabilities

### Modified Capabilities

- `yaml-loading`: what `YAML010` reports.

## Impact

`internal/yamlx`; the diagnostics reference.
