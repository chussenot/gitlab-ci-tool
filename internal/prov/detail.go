package prov

import "fmt"

// Detail holds the op-specific facts of a Derivation: the lexeme of a parsed
// scalar, the chain of an extends, the path of a !reference, and so on.
//
// There is one Detail type per Op, named after it (ParseDetail for OpParse,
// …); Op reports which. A derivation whose Detail is non-nil must carry the
// Detail type of its own op ((*Derivation).Check enforces it). Detail types
// hold only positions, paths, strings, numbers and derivation pointers, never
// tree nodes, so that prov stays at the bottom of the dependency graph.
//
// The interface is sealed: only this package defines Details. Values are
// passed and stored by value; their slice fields must not be modified once
// the Detail has been given to New.
type Detail interface {
	// Op returns the operation this detail belongs to.
	Op() Op
	// String returns a short, deterministic, human-readable summary for
	// debugging and trace output, for example `lexeme "on" tag !!bool`.
	String() string
	sealed()
}

// Style is how a node was written in YAML. Scalars use StylePlain through
// StyleFolded; collections use StyleBlock or StyleFlow. The zero value,
// StyleNone, means "not written" (a synthesised value) or unknown.
type Style uint8

// The styles.
const (
	StyleNone         Style = iota // synthesised or unknown
	StylePlain                     // plain scalar: foo
	StyleSingleQuoted              // 'foo'
	StyleDoubleQuoted              // "foo"
	StyleLiteral                   // block literal scalar: |
	StyleFolded                    // block folded scalar: >
	StyleBlock                     // block collection (indented map or "- " list)
	StyleFlow                      // flow collection: {a: 1} or [a, b]
)

var styleNames = [...]string{"none", "plain", "single-quoted", "double-quoted", "literal", "folded", "block", "flow"}

// String returns the stable name of the style: "none", "plain",
// "single-quoted", "double-quoted", "literal", "folded", "block", "flow".
func (s Style) String() string {
	if int(s) < len(styleNames) {
		return styleNames[s]
	}
	return fmt.Sprintf("style(%d)", uint8(s))
}

// IsQuoted reports whether s is a quoted scalar style. Quoted scalars are
// never resolved to non-strings by YAML 1.1 implicit typing.
func (s Style) IsQuoted() bool { return s == StyleSingleQuoted || s == StyleDoubleQuoted }

// ParseDetail is the Detail of OpParse: how a value was written.
type ParseDetail struct {
	// Lexeme is the scalar's source text as written, quotes and block
	// indicators excluded (for `"a\tb"` it is `a\tb` with the backslash).
	// Empty for collections.
	Lexeme string
	// Style is the YAML presentation style.
	Style Style
	// Tag is the resolved YAML tag in its short form ("!!str", "!!int",
	// "!!map", "!reference", …): the explicit tag when one was written,
	// otherwise the tag YAML 1.1 resolution chose.
	Tag string
	// Explicit reports whether Tag was written in the source.
	Explicit bool
}

// CoerceDetail is the Detail of OpCoerce: a plain scalar's implicit typing.
type CoerceDetail struct {
	// Lexeme is the original text ("on", "1.10", "010").
	Lexeme string
	// Rule names the YAML 1.1 resolution rule applied, as the YAML layer
	// defines it, for example "bool", "int-octal", "int-sexagesimal",
	// "float", "null", "timestamp".
	Rule string
	// Tag is the resulting tag ("!!bool", "!!int", …).
	Tag string
}

// AliasDetail is the Detail of OpAlias: an *alias expanded.
type AliasDetail struct {
	// Anchor is the anchor name, without "&" or "*".
	Anchor string
	// Alias is the position of the "*name" token.
	Alias Span
	// Anchored is the position of the "&name" token (zero if unknown).
	Anchored Span
}

// YAMLMergeDetail is the Detail of OpYAMLMerge: keys contributed by "<<:".
type YAMLMergeDetail struct {
	// Key is the position of the "<<" key.
	Key Span
	// Order is the position of each merged map, in the order the merge
	// applied them (for `<<: [*a, *b]`, a then b).
	Order []Span
	// Index is the index in Order of the map that supplied this value.
	Index int
}

// DuplicateKeyDetail is the Detail of OpDuplicateKey.
type DuplicateKeyDetail struct {
	// Key is the repeated key's string form.
	Key string
	// Occurrences is the position of every occurrence of the key in the
	// mapping, in document order; the last one is the winner.
	Occurrences []Span
}

// InterpolateDetail is the Detail of OpInterpolate: a $[[ ]] substitution.
type InterpolateDetail struct {
	// Inputs names the inputs read ("env" for $[[ inputs.env ]]), in order
	// of first use.
	Inputs []string
	// Functions names the interpolation functions applied (expand_vars,
	// truncate, posix_escape, …), in application order.
	Functions []string
	// Template is the position of the template string.
	Template Span
}

// InputDefaultDetail is the Detail of OpInputDefault.
type InputDefaultDetail struct {
	// Input is the input name.
	Input string
}

// IncludeMergeDetail is the Detail of OpIncludeMerge: included documents
// deep-merged into the root.
type IncludeMergeDetail struct {
	// Docs are the documents whose maps were merged, in merge order (later
	// wins). The root document, when part of the merge, is last.
	Docs []DocID
	// Edges are the indexes, in the include graph's edge list
	// (include.Graph.Edges, GitLab processing order), of the include entries
	// that brought Docs in, parallel to Docs; -1 for the root document.
	Edges []int
}

// OverrideDetail is the Detail of OpOverride: a merge replaced a value.
type OverrideDetail struct {
	// Cause is the merge-like operation that caused the override:
	// OpIncludeMerge, OpYAMLMerge, OpDuplicateKey, OpExtends, OpDefault,
	// OpInheritVariables, OpMatrixExpand, OpPolicyInject.
	Cause Op
	// Winner is the document the winning value came from.
	Winner DocID
	// Losers are the documents of the shadowed values, parallel to the
	// derivation's Shadowed list.
	Losers []DocID
	// Edge is, for an include override, the index in the include graph's
	// edge list of the include that supplied the winning value (-1 for the
	// root document or when Cause is not OpIncludeMerge).
	Edge int
}

// ExtendsLink is one job in an extends chain.
type ExtendsLink struct {
	// Name is the job (or hidden job) name.
	Name string
	// Pos is the position of the name in the extends: entry that named it;
	// zero for the first link (the inheriting job itself).
	Pos Span
}

// ExtendsDetail is the Detail of OpExtends: a key inherited from a base.
type ExtendsDetail struct {
	// Chain runs from the inheriting job (Chain[0], no position) through
	// each extends step to the base that supplied the value (the last link).
	Chain []ExtendsLink
}

// Job returns the inheriting job's name, or "" for an empty chain.
func (d ExtendsDetail) Job() string {
	if len(d.Chain) == 0 {
		return ""
	}
	return d.Chain[0].Name
}

// Base returns the name of the base that supplied the value, or "" for an
// empty chain.
func (d ExtendsDetail) Base() string {
	if len(d.Chain) == 0 {
		return ""
	}
	return d.Chain[len(d.Chain)-1].Name
}

// ReferenceDetail is the Detail of OpReference: a !reference replaced.
type ReferenceDetail struct {
	// Target is the referenced path, as written in the tag's sequence
	// (!reference [.setup, script] → .setup.script). All segments are keys.
	Target Path
	// Tag is the position of the !reference tag.
	Tag Span
}

// FlattenDetail is the Detail of OpFlatten.
type FlattenDetail struct {
	// Depth is the nesting depth that was flattened (1 for one level).
	Depth int
}

// InjectDetail is the Detail of OpInject: a value GitLab synthesises.
type InjectDetail struct {
	// Reason says why, in a phrase ("edge stage .pre", "default stage
	// list", "implicit when: on_success").
	Reason string
	// Upstream is the GitLab source that synthesises the value, as
	// "path/to/file.rb:line" at the pinned GitLab version; may be empty.
	Upstream string
}

// DefaultDetail is the Detail of OpDefault: a key inherited from default:.
type DefaultDetail struct {
	// Key is the inherited key ("image", "before_script", …).
	Key string
	// Inherit is the position of the job's inherit:default setting that
	// allowed it; zero when inheritance was implicit.
	Inherit Span
}

// InheritVariablesDetail is the Detail of OpInheritVariables.
type InheritVariablesDetail struct {
	// Variable is the variable name.
	Variable string
	// Inherit is the position of the job's inherit:variables setting that
	// allowed it; zero when inheritance was implicit.
	Inherit Span
}

// NormalizeDetail is the Detail of OpNormalize: a shorthand expanded.
type NormalizeDetail struct {
	// Entry is the GitLab entry class that performs the expansion, as named
	// upstream ("Entry::Image", "Entry::Needs").
	Entry string
}

// MatrixVar is one variable of a parallel:matrix row.
type MatrixVar struct {
	Name, Value string
}

// MatrixExpandDetail is the Detail of OpMatrixExpand: one parallel instance.
type MatrixExpandDetail struct {
	// Instance is the 1-based instance number and Total the instance count,
	// as in GitLab's "build 2/5".
	Instance, Total int
	// Name is the generated job name ("build: [aws, eu]" or "build 2/5").
	Name string
	// Row is the matrix row, empty for plain parallel: N.
	Row []MatrixVar
}

// PolicyInjectDetail is the Detail of OpPolicyInject.
type PolicyInjectDetail struct {
	// Fixture names the record the value came from: for a recorded injection,
	// "<kind>: <source>".
	Fixture string
}

func (ParseDetail) sealed()            {}
func (CoerceDetail) sealed()           {}
func (AliasDetail) sealed()            {}
func (YAMLMergeDetail) sealed()        {}
func (DuplicateKeyDetail) sealed()     {}
func (InterpolateDetail) sealed()      {}
func (InputDefaultDetail) sealed()     {}
func (IncludeMergeDetail) sealed()     {}
func (OverrideDetail) sealed()         {}
func (ExtendsDetail) sealed()          {}
func (ReferenceDetail) sealed()        {}
func (FlattenDetail) sealed()          {}
func (InjectDetail) sealed()           {}
func (DefaultDetail) sealed()          {}
func (InheritVariablesDetail) sealed() {}
func (NormalizeDetail) sealed()        {}
func (MatrixExpandDetail) sealed()     {}
func (PolicyInjectDetail) sealed()     {}

// Op returns OpParse.
func (ParseDetail) Op() Op { return OpParse }

// Op returns OpCoerce.
func (CoerceDetail) Op() Op { return OpCoerce }

// Op returns OpAlias.
func (AliasDetail) Op() Op { return OpAlias }

// Op returns OpYAMLMerge.
func (YAMLMergeDetail) Op() Op { return OpYAMLMerge }

// Op returns OpDuplicateKey.
func (DuplicateKeyDetail) Op() Op { return OpDuplicateKey }

// Op returns OpInterpolate.
func (InterpolateDetail) Op() Op { return OpInterpolate }

// Op returns OpInputDefault.
func (InputDefaultDetail) Op() Op { return OpInputDefault }

// Op returns OpIncludeMerge.
func (IncludeMergeDetail) Op() Op { return OpIncludeMerge }

// Op returns OpOverride.
func (OverrideDetail) Op() Op { return OpOverride }

// Op returns OpExtends.
func (ExtendsDetail) Op() Op { return OpExtends }

// Op returns OpReference.
func (ReferenceDetail) Op() Op { return OpReference }

// Op returns OpFlatten.
func (FlattenDetail) Op() Op { return OpFlatten }

// Op returns OpInject.
func (InjectDetail) Op() Op { return OpInject }

// Op returns OpDefault.
func (DefaultDetail) Op() Op { return OpDefault }

// Op returns OpInheritVariables.
func (InheritVariablesDetail) Op() Op { return OpInheritVariables }

// Op returns OpNormalize.
func (NormalizeDetail) Op() Op { return OpNormalize }

// Op returns OpMatrixExpand.
func (MatrixExpandDetail) Op() Op { return OpMatrixExpand }

// Op returns OpPolicyInject.
func (PolicyInjectDetail) Op() Op { return OpPolicyInject }

// String summarises the detail: `lexeme "on" style plain tag !!bool`.
func (d ParseDetail) String() string {
	return fmt.Sprintf("lexeme %q style %s tag %s", d.Lexeme, d.Style, d.Tag)
}

// String summarises the detail: `"on" by rule bool to !!bool`.
func (d CoerceDetail) String() string {
	return fmt.Sprintf("%q by rule %s to %s", d.Lexeme, d.Rule, d.Tag)
}

// String summarises the detail: `*name at <pos>`.
func (d AliasDetail) String() string { return fmt.Sprintf("*%s at %s", d.Anchor, d.Alias) }

// String summarises the detail: `<< at <pos>, map 1 of 2`.
func (d YAMLMergeDetail) String() string {
	return fmt.Sprintf("<< at %s, map %d of %d", d.Key, d.Index+1, len(d.Order))
}

// String summarises the detail: `key "k" written 3 times`.
func (d DuplicateKeyDetail) String() string {
	return fmt.Sprintf("key %q written %d times", d.Key, len(d.Occurrences))
}

// String summarises the detail: `inputs [a b] functions [truncate]`.
func (d InterpolateDetail) String() string {
	return fmt.Sprintf("inputs %v functions %v", d.Inputs, d.Functions)
}

// String summarises the detail: `input "name"`.
func (d InputDefaultDetail) String() string { return fmt.Sprintf("input %q", d.Input) }

// String summarises the detail: `docs [doc1 doc2 doc0]`.
func (d IncludeMergeDetail) String() string { return fmt.Sprintf("docs %v", d.Docs) }

// String summarises the detail: `by include-merge, doc0 over [doc1]`.
func (d OverrideDetail) String() string {
	return fmt.Sprintf("by %s, %s over %v", d.Cause, d.Winner, d.Losers)
}

// String summarises the detail: `job → .base → .common`.
func (d ExtendsDetail) String() string {
	s := ""
	for i, l := range d.Chain {
		if i > 0 {
			s += " → "
		}
		s += l.Name
	}
	return s
}

// String summarises the detail: `!reference [.setup, script]`.
func (d ReferenceDetail) String() string {
	s := "!reference ["
	for i := range d.Target.Len() {
		if i > 0 {
			s += ", "
		}
		s += d.Target.At(i).String()
	}
	return s + "]"
}

// String summarises the detail: `depth 1`.
func (d FlattenDetail) String() string { return fmt.Sprintf("depth %d", d.Depth) }

// String summarises the detail: the reason, then the upstream source if any.
func (d InjectDetail) String() string {
	if d.Upstream == "" {
		return d.Reason
	}
	return d.Reason + " (" + d.Upstream + ")"
}

// String summarises the detail: `key image`.
func (d DefaultDetail) String() string { return "key " + d.Key }

// String summarises the detail: `variable NAME`.
func (d InheritVariablesDetail) String() string { return "variable " + d.Variable }

// String summarises the detail: the entry class.
func (d NormalizeDetail) String() string { return d.Entry }

// String summarises the detail: `instance 2/5 "name"`.
func (d MatrixExpandDetail) String() string {
	return fmt.Sprintf("instance %d/%d %q", d.Instance, d.Total, d.Name)
}

// String summarises the detail: `fixture <id>`.
func (d PolicyInjectDetail) String() string { return "injection " + d.Fixture }
