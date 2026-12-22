# Tasks

One bead, gct-auo.12. `tasks.md` is right about scope, beads about status
([agent-workflow.md](../../../../docs/explanation/agent-workflow.md)).

## 1. Ruby as a profile setting (gct-auo.12)

- [x] 1.1 Pin both Rubies, default first; the oracle refuses any other and records under each; verify `oracle record --check` passes under both
- [x] 1.2 Re-record the corpus under 3.3.14, with a second recording where 3.4.13 differs; verify compat accepts both and refuses a variant without a default
- [x] 1.3 Add `ruby` to the profile and `--setting`; verify the Go replay passes for both values
- [x] 1.4 Remove the tier-2 `ruby-version` rule; verify `tier2 compare` reports 0 unexplained
