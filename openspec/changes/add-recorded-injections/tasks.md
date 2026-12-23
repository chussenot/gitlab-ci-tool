# Tasks

One group, the bead `gct-0pl`.

## 1. Recorded injections (gct-0pl)

- [ ] 1.1 `internal/inject`: parse and validate the file, load its content, merge; verify unit tests of the merge and `Derivation().Check()`
- [ ] 1.2 Stage 5b in `internal/engine`, the `--injections` flag, `dump --stage injected`, `TOOL003`; verify goldens
- [ ] 1.3 Extend `internal/invariants` to `policy-inject`; verify `go test ./internal/invariants`
- [ ] 1.4 Document the flag, the file and the limit; verify `mise run check`
