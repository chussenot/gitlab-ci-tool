// Package prov is the vocabulary of provenance: where a value was written
// and what happened to it on its way to the final configuration.
//
// It is the bottom layer of the module (docs/explanation/architecture.md
// §4.1): it imports nothing from this module and performs no I/O, so every
// other package (tree, diag, yamlx, include, extends, reference, explain,
// render, …) can depend on it.
//
// # Contents
//
//   - [DocID], [Pos] and [Span]: positions in source documents. Lines and
//     columns are 1-based, columns count Unicode code points (libyaml's and
//     Psych's convention), offsets are 0-based byte offsets. [PosOf] computes
//     a Pos from document bytes.
//   - [Stage]: the ordered processing stages, named as `dump --stage` names
//     them (loaded, included, extended, referenced, merged, injected,
//     composed, normalized), plus logic and simulate.
//   - [Op]: what happened to a value (parse, coerce, alias, yaml-merge, …).
//   - [Derivation]: one immutable step of a value's history. Derivations form
//     a DAG through their inputs (the values that contributed) and their
//     shadowed values (the definitions that lost); its leaves are parse
//     derivations pointing at source positions, or inject / policy-inject
//     derivations for values that GitLab synthesises. Each derivation may
//     carry a [Detail] with op-specific facts.
//   - [Decision]: the record of a rule evaluation (workflow:rules, job rules,
//     include:rules, only/except), which produces a decision rather than a
//     value.
//   - [Path]: the address of a value, as typed segments, rendered in GitLab
//     form, as a JSON Pointer or dotted, and parsed back from the dotted form.
//
// The design is specified in docs/explanation/provenance.md and
// docs/explanation/decisions/0003-provenance-carrying-value-tree.md.
//
// # Immutability
//
// A Derivation cannot be changed after [New] returns it, so it can be shared
// freely between stage snapshots and goroutines. Slices returned by its
// accessors are shared with the derivation and must not be modified. A
// [Detail] passed to New must not be modified afterwards either. [Path] values
// are immutable: every builder returns a new Path and never aliases the
// receiver's storage.
package prov
