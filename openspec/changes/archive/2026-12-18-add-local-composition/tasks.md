# Tasks

Each numbered group is one bead of the Slice 1 epic (`gct-95f`); the bead id is in the
heading. Groups are in dependency order. `tasks.md` is right about scope, beads about status
([agent-workflow.md](../../../../docs/explanation/agent-workflow.md)). Every group lands its own
tests and fixtures; "fixtures pass" means against tier-1 recordings at 19.7.0-ee.

## 1. Specify the slice (gct-rtl)

- [x] 1.1 Write proposal, design and the eight capability specs of this change; verify `openspec validate add-local-composition --strict` passes
- [x] 1.2 Check the scope against implementation-plan.md §3.1 row by row; verify every "In" item is a requirement and every "Out" item yields a `TOOL` scenario

## 2. Implement gitlabversion and a minimal evalctx (gct-qu5)

- [x] 2.1 Hold the pin, limits (YAML size and depth, 150 includes, total include size, extends depth 10), feature-flag and setting defaults in one `Profile`; verify no limit is a literal in a stage package
- [x] 2.2 Apply `--setting` and `--feature-flag` overrides to the Profile; verify with unit tests, including a usage error on an unknown name

## 3. Implement prov (gct-802)

- [x] 3.1 Implement `Pos`, `Span`, `DocID`, `Stage`, `Op` and `Derivation` with `Detail` holding no tree nodes; verify the layering test passes
- [x] 3.2 Implement `Path` and its three renderings; verify `jobs:build:rules:rule`, `/build/rules/0/if` and `build.rules[0].if` for one path and that the dotted form round-trips
- [x] 3.3 Verify columns count code points and offsets count bytes on a multi-byte line (provenance spec)

## 4. Implement tree (gct-84z)

- [x] 4.1 Implement immutable nodes of every kind and the ordered `Map` with typed keys (`1`, `"1"`, `:"1"` distinct) and a `Builder`; verify unchanged subtrees are shared by pointer
- [x] 4.2 Implement `DeepMerge` with ActiveSupport semantics recording `override` and shadowed values; verify the property test against a reference implementation on plain values

## 5. Implement diag (gct-cl8)

- [x] 5.1 Implement the diagnostic model and the code registry for `YAML`, `SRC`, `INC`, `EXT`, `REF`, `LINT`, `TOOL`; verify a duplicate or renumbered code fails a test
- [x] 5.2 Generate the reference page of codes into docs/reference/ and check it in CI; verify a stale page fails
- [x] 5.3 Implement the GitLab-view projection; verify it returns only reported diagnostics, in evaluation order

## 6. Vendor the libyaml port (gct-mnf)

- [x] 6.1 Vendor the six MIT files of `go.yaml.in/yaml/v3` into `internal/yamlx/libyaml` with byte offsets on marks and exported events and problem/context marks; verify start and end marks carry line, column and offset
- [x] 6.2 Write `VENDORED.md` (upstream version, every local change) and the notices in `NOTICE`; verify a re-vendor is reproducible and `go.mod` gains no dependency

## 7. Record the YAML corpus as fixtures (gct-9ca)

- [x] 7.1 Convert the 90 inputs of `tools/yaml-divergence` into `testdata/compat/yaml/` cases with feature ids and record them; verify every `yaml.*` id has a valid and an invalid case or a written reason
- [x] 7.2 Point the `tools/yaml-divergence` README at the fixtures; verify `mise run check-docs` passes

## 8. Port the Psych constructor (gct-vym)

- [x] 8.1 Port scalar resolution, explicit tags and restricted classes; verify the `yaml.scalars` and `yaml.tags` fixtures pass
- [x] 8.2 Implement anchors, aliases (shared nodes), merge keys, duplicate keys, typed keys and symbolisation with their derivations; verify the matching `yaml.*` fixtures pass and an alias bomb stays cheap in a benchmark
- [x] 8.3 Construct `!reference` tags and enforce raw size and depth limits before allocation, with the parsed-size estimate flagged uncertain; verify `yaml.reference-tag` and `yaml.limits.*` fixtures

## 9. Add the splitter and Psych-format errors (gct-tk3)

- [x] 9.1 Implement the `MultiDocYaml` split, the leading-directive rule and the header rule, with a header reported as `TOOL`; verify the `yaml.split` fixtures
- [x] 9.2 Implement piece-relative error lines and the loader's rescue table, encoding included; verify `yaml.errors` and `yaml.encoding` fixtures under the category policy

## 10. Implement source (gct-70s)

- [x] 10.1 Implement the `Resolver` interface, `Document` and the `Worktree` resolver with GitLab's local path rules; verify a path escaping the root yields `SRC` and documents carry the sha256 of their bytes
- [x] 10.2 Verify with the layering test that only `source` and `cli` import `os`

## 11. Mine and write the composition fixtures (gct-c9s)

- [x] 11.1 Record about 60 cases mined from `multi_doc_yaml_spec`, `loader/yaml_spec`, `extendable_spec`, `tags/*_spec` and local cases of `external/processor_spec`; verify each `source:` names the spec and line
- [x] 11.2 Write and record about 20 hand-written cases: merge order, the `include:` deletion rule, lint versus pipeline mode, two invalid siblings, the three-file example; verify each include, extends, reference and edge-stage feature id has a valid and an invalid case

## 12. Implement local includes (gct-z7t)

- [x] 12.1 Implement the mapper order with local includes only, recursion with per-file loading, merge order and the deletion rule, recording `include-merge` and `override`; verify `include.local`, `include.local.nested` and `include.merge-order` fixtures
- [x] 12.2 Implement the include limits, both modes and the first-error rule; verify `include.limits` and `include.modes` fixtures
- [x] 12.3 Report every out-of-scope include form as its own `TOOL` diagnostic; verify one scenario per form
- [x] 12.4 Build `include.Graph` in processing order with each edge's span; verify on the three-file example

## 13. Implement extends (gct-13u)

- [x] 13.1 Implement base resolution, order, the depth limit and every error message, keeping `extends:`; verify the `extends` fixtures pass
- [x] 13.2 Record `extends` derivations naming each base with its position, and recovery by dropping the broken edge; verify recovery scenarios in unit tests

## 14. Implement !reference resolution (gct-e8f)

- [x] 14.1 Implement lookup, nested resolution, circular detection and every message, without flattening; verify the `reference` fixtures pass
- [x] 14.2 Record `reference` derivations pointing at the tag and the referenced value, and recovery by null; verify no `Ref` node remains after the stage

## 15. Implement edge stages (gct-txx)

- [x] 15.1 Wrap an array `stages:` in `.pre` and `.post` with `inject` derivations; verify `stages.edge` fixtures, one without `stages:`

## 16. Implement the engine (gct-dmv)

- [x] 16.1 Orchestrate stages 1–5 with snapshots, recovery, the GitLab view and `Certain`; verify `merged` equals `merged_yaml` on every passing fixture
- [x] 16.2 Switch the compat runner from the stub to the engine; verify the runner compares `merged` and leaves `jobs` not implemented

## 17. Implement render (gct-0x1)

- [x] 17.1 Write deterministic YAML and JSON emitters with `"schema": "gitlab-ci-tool/v1"`; verify a round trip through `yamlx` gives an equal tree and no `range` over a Go map exists in the package
- [x] 17.2 Render derivations as text and as the JSON `$prov` tables; verify on the three-file example

## 18. Implement explain (gct-zi8)

- [x] 18.1 Implement origin, job trace and include chain queries reading derivations only; verify `explain build.image` on the three-file example and the nearest-path message for a missing path

## 19. Implement the CLI commands (gct-ro1)

- [x] 19.1 Implement `dump`, `includes`, `explain`, `trace`, `check`, `version` and the global flags; verify CLI golden tests in text and JSON for each command
- [x] 19.2 Implement exit codes 0/1/2/3 and not-implemented answers for `diff`, `lock`, `simulate` and `check --format gitlab`; verify a golden per exit code and that `check` never exits 0
- [x] 19.3 Verify `trace --job build` on the three-file example matches its golden, every value with a source position

## 20. Add provenance invariants and determinism tests (gct-m6r)

- [x] 20.1 Run erasure, completeness, soundness and override correctness on every fixture; verify one negative test per invariant
- [x] 20.2 Run each case twice in one process and once with `GOMAXPROCS=1`; verify byte-identical outputs

## 21. Add baseline benchmarks and fuzz seeds (gct-8ic)

- [x] 21.1 Benchmark the template corpus and a 1,000-job configuration with 3-level `extends`, with the provenance-stub build tag; verify baselines are written in testing.md §7
- [x] 21.2 Add `yamlx` fuzz targets with a seed corpus; verify they run in `go test`

## 22. Compare GitLab's templates (gct-5k5)

- [x] 22.1 Record the 134 templates wrapped as `templates_spec.rb` does; verify `merged` is identical for every template that loads and incomplete ones are listed with the feature that stopped them

## 23. Document the slice (gct-6ki)

- [x] 23.1 Rewrite docs/reference/cli.md (commands, exit codes, the usage-error change) and write the first tutorial on the three-file example with the docs-curator agent; verify `mise run check-docs` and `mise run docs-build` pass
- [x] 23.2 Run the tutorial's commands in CI against the built binary and regenerate the matrix; verify the slice-1 features show their real status

## Workflow follow-up

- Close the exit gate `gct-ze8` once its criteria are observed on main, including revised
  effort estimates for slices 2–5.
- Archive this change after review; its eight specs become `openspec/specs/`.
