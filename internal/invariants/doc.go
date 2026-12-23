// Package invariants checks the provenance and determinism invariants of
// docs/explanation/testing.md §4–§5 on a real engine run. GitLab has no
// provenance, so no oracle exists for it: these invariants are its test.
//
// It is test-support code, like compat: nothing in the product imports it, and
// it is outside the layer table (internal/archtest lists it as Unchecked). Its
// tests run [Check] on every compatibility case under testdata/compat, on
// configurations from [Generate], and from a fuzz target.
//
// # What Check asserts
//
// On every snapshot of an engine.Result, and on its Result#builds, for every node (values and map keys,
// through aliases and !reference payloads):
//
//   - derivation: the node has a derivation; Derivation.Check passes (legal
//     op for its stage, inputs where needed, no cycle); every derivation
//     reachable from it was produced by the snapshot's stage or an earlier
//     one; only the operations of slices 1 to 3 appear.
//   - origin: the node has at least one origin, every origin is a parse (with
//     a position) or an inject derivation.
//   - position: every position of every reachable derivation is inside a
//     registered document, and its line and column are what prov.PosOf
//     computes from the document's bytes at its offset.
//   - lexeme: for every parse derivation of a scalar, the source bytes at its
//     span, past anchors and tags, are its lexeme: as written for a plain
//     scalar, between the quotes for a quoted one, after the indicator line
//     for a block scalar. For a node read directly from a plain or quoted
//     scalar on one line, its string value is the lexeme as YAML unquotes it.
//   - override: every override derivation has one winner and at least one
//     shadowed value; each shadowed value was produced no later than the
//     override, and is a value of an earlier snapshot or ends at sources of a
//     registered document; the winner was not written at the same places
//     (origins) as any loser; its detail's winner and loser documents hold
//     an origin of each side, and its cause is recorded by its stage.
//   - monotonic: from the extended snapshot on, a node whose derivation is
//     older than the snapshot's stage has a derivation that was already a
//     node's derivation in the previous snapshot; at any snapshot, a value
//     equal to the one at the same path in the previous snapshot whose
//     derivation is older than the stage keeps the very same derivation.
//   - reference: in the referenced snapshot, a value at the position of a
//     !reference of the extended snapshot has a derivation whose inputs reach
//     that tag's derivation, so the route (extends, <<) that brought the tag
//     there is kept.
//   - diag: no internal error (a recovered panic); at most one GitLab-view
//     error from the stages that stop at their first, and it is
//     Diags.Fatal() (after the CI Lint's HTTP 500 the GitLab view is empty
//     instead); nothing is in the GitLab view after it; every reported
//     diagnostic has GitLab's message; the Certain marks flip exactly once,
//     after the first incomplete code; a failed run has no merged value;
//     ExitCode is Diags.ExitCode(Complete). All of it holds after a simulation too.
//
// Determinism, erasure equivalence and override correctness by removing the
// winning include need several runs or the recorded result, and are in the
// tests ([Outputs], [Strip]).
package invariants
