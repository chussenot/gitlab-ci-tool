// Package explain answers provenance questions about a final configuration
// tree (docs/explanation/provenance.md §4): where one value comes from
// (Explain), where every value of a job comes from (Trace), and which values
// a source line contributes to (WhereUsed). It only reads the derivations the
// stages recorded; it computes nothing about the configuration.
//
// It is layer L4 (docs/explanation/architecture.md §4.1): it imports prov,
// tree, source (for document names) and render (for the derivation DAG in
// text output), performs no I/O and takes no flags; the CLI wires it.
//
// # Paths
//
// Resolve reads a user-written path in three forms: dotted (build.script[0],
// build.script.0, .go-template.image), GitLab's colon form
// (jobs:build:script) and JSON Pointer (/build/script/0). A missing path is a
// *NotFoundError naming the longest existing prefix, the keys there (closest
// first) and the nearest existing path (build.imag → build.image).
//
// # Documents
//
// A Graph gives document names and include edges, so every position comes with
// its include chain: templates/base.yml ← templates/language.yml (include[0])
// ← .gitlab-ci.yml (include[0]). It may be nil.
//
// # Determinism
//
// Every list follows the tree's key order, the derivations' input order or
// document IDs; Go maps are used only as sets and indexes, never iterated to
// produce output. The same tree and graph always give the same bytes.
//
// # JSON form
//
// Explanation.JSON, JobTrace.JSON and Uses.JSON emit indented JSON whose field
// names are stable (they are part of the output contract) and whose objects
// always carry every field: absent positions are null, absent strings "",
// absent lists []. Paths are dotted strings (prov.Path.Dotted).
//
//	Position    {"doc": 0, "file": ".gitlab-ci.yml", "line": 4, "col": 10,
//	             "offset": 51, "end_line": 4, "end_col": 21, "end_offset": 62}
//	ChainLink   {"doc", "file", "kind", "location",
//	             "edge": index in Graph.Edges or -1 for the root,
//	             "index": include item index or -1, "entry": Position|null}
//	Origin      {"op": "parse"|"inject"|"policy-inject", "pos": Position|null,
//	             "lexeme", "tag", "style", "reason", "upstream",
//	             "includes": [ChainLink, … from the document up to the root]}
//	ExtendsLink {"name", "pos": Position|null}
//	Step        {"depth", "op", "stage", "pos": Position|null, "detail",
//	             "cause" (override), "chain": [ExtendsLink] (extends),
//	             "target" (reference), "tag": Position|null (reference, alias),
//	             "anchor" (alias), "docs": [file] (include-merge)}
//	Override    {"op", "cause", "at": Position|null, "value",
//	             "lost": Derived}
//	Derived     "origins": [Origin], "steps": [Step], "overrides": [Override]
//
//	Explanation {"path", "pointer", "kind", "value", …Derived}
//	JobTrace    {"job", "path", "pos": Position|null, "includes": [ChainLink],
//	             "expanded": {"from", "pos": Position|null, "instance", "total",
//	                          "row": Position|null, "combination": ["P=gcp"]} (a generated job only),
//	             "groups": [{"source": "own"|"include"|"extends"|"reference"|"injected",
//	                         "file", "doc", "chain": [ExtendsLink], "base",
//	                         "target", "tag": Position|null,
//	                         "entries": [{"path", "key", "kind", "value", …Derived}]}]}
//	Uses        {"uses": [{"path", "kind", "value",
//	                       "role": "origin"|"via"|"shadowed", "op", "pos": Position}]}
//
// "value" is the value in Ruby's inspect form ("golang:1.25" with its quotes,
// ["docker"]); "kind" is the tree.Kind name. "detail" is the prov.Detail
// summary, where documents appear as doc<N>.
package explain
