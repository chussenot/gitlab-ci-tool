# Tasks

The change is one bead, `gct-vsc.5`.

## 1. Injected reserved stages (gct-vsc.5)

- [x] 1.1 Report an injected job in a reserved stage as not checked; verify with `TestInjectedReservedStage` and the golden `check-injected-policy-stage`
- [x] 1.2 Skip the stage order of its needs and dependencies; verify with `TestInjectedReservedStage`
- [x] 1.3 Update the CLI reference, the how-to on stages, the plan and the text of `LOG002`; verify with `mise run check`
