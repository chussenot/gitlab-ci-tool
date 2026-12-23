// Package tree is the value model of the engine: an immutable, ordered,
// provenance-carrying tree of Ruby-like values, the Go counterpart of the
// Ruby hashes, arrays and scalars GitLab passes from stage to stage
// (docs/explanation/architecture.md §5.2, ADR-0003).
//
// It is layer L0: it imports only internal/prov, internal/rubycompat/rstr (for
// Ruby's inspect of Strings and Symbols) and the standard library, and
// performs no I/O.
//
// # Nodes
//
// A *Node is one value. Its Kind is one of KindNull, KindBool, KindInt,
// KindFloat, KindStr, KindSym, KindBytes, KindSeq, KindMap, KindRef (an
// unresolved !reference) and KindTmpl (a string with $[[ ]] blocks, only
// inside the load stage). Every node also carries:
//
//   - a Span: where the value was written, the zero Span for values the
//     engine synthesises;
//   - the explicit Tag written in the source ("!reference", "!!str"), "" when
//     none was written;
//   - the YAML presentation Style (prov.Style);
//   - a Derivation, never nil: how the value came to exist.
//
// The Symbol of a non-ASCII !!binary String (ToSym, IsBinary) is another
// Symbol, and another key, than the UTF-8 one with the same bytes.
//
// Build nodes with the New* constructors, passing a Meta. A Meta without a
// Derivation makes the constructor panic: a value without provenance is a
// programming error.
//
// # Immutability and sharing
//
// Nodes and Maps never change after construction. Constructors copy the
// slices they are given; accessors never expose internal storage. Stages build
// new trees, sharing every unchanged subtree by pointer, so its provenance is
// kept for free and stage snapshots cost only what changed. A MapBuilder
// derived from an existing Map shares the Map's storage until its first
// modification (copy on write). Nodes can therefore be read concurrently.
//
// # Ruby semantics
//
// The rules below reproduce what GitLab's Ruby code observes:
//
//   - Equal is Ruby's eql?: 1 and 1.0 differ, "a" and :a differ, maps compare
//     without regard to order (Hash#eql?), sequences in order. Provenance,
//     tags, styles and spans are ignored. See Equal for the corner cases.
//   - Map keys are nodes and keep their Ruby type, position and derivation.
//     Two keys are the same key when they are Equal (KeyOf): 1, "1" and :"1"
//     are three distinct keys.
//   - After the load stage GitLab has symbolised every String key
//     (deep_symbolize_keys), and every later lookup — job names, !reference
//     paths, keyword access — uses Symbols. Map.Get therefore matches Sym keys
//     only; a quoted "1": key (a Sym after symbolisation) is reachable, an
//     unquoted 1: key (an Integer) is not, exactly as in GitLab. Code that runs
//     before symbolisation uses Map.GetStr; any other key type is found with
//     Map.Lookup and a key node.
//
// # Merges
//
// DeepMerge reproduces ActiveSupport's Hash#deep_merge (include merging,
// extends); Merge reproduces Ruby's shallow Hash#merge (YAML merge keys,
// which Psych applies with Hash#merge!). Both record each replaced value with
// a prov.OpOverride derivation whose Shadowed edge leads to the loser.
//
// # Aliases
//
// A YAML alias is a thin node (NewAlias) pointing at the anchored node. It is
// transparent for every value accessor, so an alias bomb costs one node per
// alias use, as in Ruby, but IsAlias and its own OpAlias derivation keep it
// distinguishable for provenance.
//
// # Plain values
//
// Erase converts a tree to plain Go values (ordered maps, Symbol, Template, …)
// with provenance stripped, for tests and renderers.
package tree
