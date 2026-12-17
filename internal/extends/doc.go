// Package extends is stage 3 of the engine: it resolves `extends:` over the
// configuration produced by the include stage, as GitLab's
// Config::Extendable does (docs/explanation/architecture.md §3,
// docs/explanation/research/processing-pipeline.md §3.3).
//
// It is layer L2: it imports prov, tree, diag and gitlabversion, and no other
// stage package.
//
// # What GitLab does
//
// Every top-level entry, in key order, whose value is a mapping holding an
// `extends` key is extended: each name it lists (a string or an array; each
// item is converted with to_s and looked up as a Symbol) is resolved
// recursively, the resolved bases are deep-merged in the listed order, and
// the entry's own mapping is deep-merged on top (ActiveSupport deep_merge,
// tree.DeepMerge). Any top-level mapping is eligible, hidden or not, job or
// not. The `extends` key and the hidden bases stay in the result.
//
// Before resolving its bases, each entry on the walk checks, in this order:
// unknown names (EXT001), names whose value is not a mapping (EXT002), more
// than Profile.MaxExtendsNesting ancestors (EXT003), and itself among its
// ancestors (EXT004, or EXT005 when the entry names itself directly). GitLab
// raises on the first of these and stops; the message names the entry where
// the walk found it, byte for byte as GitLab writes it.
//
// # Recovery
//
// The tool does not stop. It records the error, drops the broken edge (the
// unknown or invalid names, or the edge into an entry too deep or closing a
// cycle) and goes on with the other bases and entries. Every diagnostic is
// returned with its GitLab message; recording them in a diag.List keeps only
// the first in the GitLab view, as GitLab would. The returned tree is then
// the recovered one: GitLab itself produces no configuration at all after an
// extends error.
//
// # Provenance
//
// Every value a job inherits from a base, at any depth (the value, and each
// item or entry below it), is a copy carrying a prov.OpExtends derivation
// whose input is the base's value and whose prov.ExtendsDetail chain runs
// from the inheriting entry through every base the value came through, each
// with the position of its name in the extends list that named it. Values
// replaced by a later base or by the entry's own mapping get prov.OpOverride
// derivations with cause prov.OpExtends, recorded by tree.DeepMerge.
package extends
