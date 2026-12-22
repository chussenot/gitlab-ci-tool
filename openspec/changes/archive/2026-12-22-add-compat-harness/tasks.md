# Tasks

Each numbered group is one bead of the Slice 0 epic (`gct-311`); the bead id is in the
heading. `tasks.md` is right about scope, beads about status
([agent-workflow.md](../../../../docs/explanation/agent-workflow.md)).

## 1. Specify the fixture format and oracle protocol (gct-12f)

- [x] 1.1 Write proposal, design and the five capability specs of this change; verify `openspec validate add-compat-harness --strict` passes
- [x] 1.2 Check every field and policy of docs/reference/fixture-format.md against the specs; verify each table row is named in a requirement

## 2. Run the oracle spike on Ruby 3.4.13 (gct-wjh)

- [x] 2.1 Move `tools/oracle-spike` to Ruby 3.4.13 and rerun the yaml-divergence corpus; verify the Psych and libyaml versions are written into research/yaml-and-interpolation.md §6
- [x] 2.2 List every message that differs from Ruby 3.3 (Psych, `inspect` of hashes); verify the list is in the same section and a `bd remember` note holds the versions

## 3. Build the tier-1 oracle (gct-7h0)

- [x] 3.1 Write the container image pinning Ruby and the GitLab commit read from `gitlab-pin.yaml`, booting through `spec/fast_spec_helper.rb`; verify a how-to builds it from scratch
- [x] 3.2 Implement `tools/oracle run <case>` printing the protocol JSON, tagged values included; verify on single-file cases in lint and pipeline modes (oracle-protocol spec scenarios)
- [x] 3.3 Fill the stamp from the running interpreter and the consulted flags and settings; verify every stamp field is present and matches the pin
- [x] 3.4 Document every stub with the infrastructure it replaces; verify no stub changes CI configuration logic

## 4. Serve include:local from the case's files (gct-09c)

- [x] 4.1 Back repository access with the archive's files at the local-file content fetch seam; verify a three-file case (root → include → nested include) records `merged` and `includes`
- [x] 4.2 Verify a missing file yields GitLab's own ``Local file `x` does not exist!`` message in both modes

## 5. Write the fixture runner (gct-7xd)

- [x] 5.1 Write the byte-level txtar reader and writer and the case loader with every format check of the compat-fixtures spec; verify each invalid-case scenario with a unit test
- [x] 5.2 Implement the policies `exact` and `category` (the `set` policy was dropped from the spec: no field needs it), and the not-implemented rule; verify each compat-comparison scenario with a unit test on synthetic results
- [x] 5.3 Implement the strict known-differences list; verify unlisted mismatch, listed pass and stale entry all fail
- [x] 5.4 Write the per-case results file; verify two runs give byte-identical files and `go test ./...` needs no Ruby, Docker or network
- [x] 5.5 Seed `tools/compatgen/features.txt` from the current matrix; verify every id of the hand-written matrix is in it

## 6. Add the recorder (gct-n65)

- [x] 6.1 Implement `tools/oracle record <path>...` writing canonical JSON into the archive; verify a second run changes no file
- [x] 6.2 Refuse a stamp that disagrees with `gitlab-pin.yaml` and continue past a failing case; verify both scenarios of the fixture-recorder spec
- [x] 6.3 Write the how-to for recording a new case and add it to `mkdocs.yml`; verify `mise run check-docs` passes

## 7. Generate the compatibility matrix (gct-rk0)

- [x] 7.1 Implement `tools/compatgen` rendering the catalogue with statuses between the markers, and a `mise` task to run it; verify the page outside the markers is byte-identical after a run
- [x] 7.2 Unit-test the status rules (Implemented needs a valid and an invalid case and no known difference); verify each compat-matrix scenario
- [x] 7.3 Add the CI check that regenerates and diffs the section; verify a hand edit inside the markers fails it

## 8. Record and replay the first ten cases (gct-1ty)

- [x] 8.1 Write ten hand-written cases across `yaml`, `include`, `extends`, `reference` and an error case, at least two with `include:local` and two invalid; verify each loads
- [x] 8.2 Record them with the oracle; verify `go test ./...` replays all ten as not implemented through the engine stub and the regenerated matrix shows every feature Not implemented

## Workflow follow-up

- Close the exit gate `gct-1xh` once its criteria are observed on main.
- Archive this change after review; its specs become `openspec/specs/compat-*`,
  `oracle-protocol` and `fixture-recorder`.
- Beads of the epic with no requirement in this change: `gct-mvz` (layering test) and
  `gct-0jg` (upstream map). They are tracked in beads only.
