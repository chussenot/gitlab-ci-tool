// Package render turns trees and derivations into deterministic text
// (docs/explanation/architecture.md §4, layer L4). It imports only lower
// layers, never ranges over a Go map to produce output, and depends on
// nothing but its inputs: the same tree always gives the same bytes.
//
//   - MergedYAML reproduces GitLab's merged_yaml, the text of
//     config.deep_stringify_keys.to_yaml, byte for byte.
//   - MergedJSON renders the oracle's ordered, tagged JSON value
//     (docs/reference/fixture-format.md).
//   - Derivation renders a derivation DAG as indented text for explain and
//     trace.
//   - StageYAML renders the tree of a stage before reference resolution:
//     !reference tags and $[[ ]] source text kept, typed keys shown
//     losslessly, never an error.
//   - ProvenanceYAML and StageYAMLProvenance append a `# doc:line` comment
//     to the end of every leaf's line, changing no other byte.
//   - ProvenanceJSON renders the tree with a "$prov" id per value and the
//     table of derivations and documents; JSONEnvelope wraps any JSON output
//     with "schema": "gitlab-ci-tool/v1" and the diagnostics; Diagnostics is
//     their plain-text form. Each shape is described on its function.
//
// # How MergedYAML matches Psych
//
// Ruby's to_yaml is two programs: Psych's YAMLTree visitor chooses a style
// request for every scalar (psych.go, scalarscan.go: visit_String, the
// ScalarScanner that decides whether "on", "1.0" or "2001-01-01" would be read
// back as something else), and libyaml's emitter turns the events into text,
// choosing the final style and folding at 80 columns (emitter.go). Both are
// ported rule by rule, for both Rubies of the pin (the profile's ruby setting,
// ADR-0011): Ruby 3.3.14 with Psych 5.1.2 and Ruby 3.4.13 with Psych 5.2.2,
// both on libyaml 0.2.5. The tests compare with text recorded from each:
// every recorded merged_yaml of testdata/compat, and testdata/render/psych.json
// (3.4.13) and psych-ruby-3.3.14.json, a generated corpus of about 1,700 cases
// that tools/render/gen_psych_goldens.rb rebuilds. Go tests need no Ruby.
//
// # Known limits
//
// These are not approximated; they return an error wrapping
// ErrUnrepresentable or are listed here as unverified:
//
//   - A tree that still holds !reference or $[[ ]] values, a Seq or Map key
//     holding a !reference, and strings or symbols that are not valid UTF-8,
//     have no merged_yaml (StageYAML renders them). Other keys are
//     stringified as deep_stringify_keys does with to_s: a Seq or Map key in
//     Ruby 3.4's inspect form ({"x" => 1}), a !reference key as
//     tree.ReferenceToS, the object address normalised as the oracle does.
//   - [[:word:]] and [[:alpha:]] come from Ruby's Unicode 15.0 tables
//     (unicode_tables.go, generated); Ruby upgrading Unicode needs a
//     regeneration.
//   - The Time and Date branches of the scalar scanner (strings such as
//     "2001-01-01 12:00:00 +05:30" that Ruby would read as a Time) are
//     emulated by range checks, verified on random samples, not proved.
//   - StageYAML has no Ruby counterpart: GitLab never dumps the earlier
//     stages. It reuses the scalar rules above and libyaml's flow-collection
//     emitter, and is checked by reading its output back with the libyaml
//     parser, not against Ruby.
//   - The CI Lint JSON (`check --format gitlab`) is not implemented.
package render
