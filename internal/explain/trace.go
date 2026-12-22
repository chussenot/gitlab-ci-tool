package explain

import (
	"sort"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The sources a trace groups values by, in the order groups are listed.
const (
	// SourceOwn: written in the job's own document.
	SourceOwn = "own"
	// SourceInclude: written in another document, merged in by an include.
	SourceInclude = "include"
	// SourceExtends: inherited from an extends base.
	SourceExtends = "extends"
	// SourceReference: the result of a !reference.
	SourceReference = "reference"
	// SourceInjected: synthesised (inject, policy-inject).
	SourceInjected = "injected"
	// SourceDefault: added by the entry stage, inherited from default: (or
	// a top-level global moved into it).
	SourceDefault = "default"
	// SourceVariables: added by the entry stage, a global variable the job
	// receives.
	SourceVariables = "variables"
	// SourceImplicit: added by the entry stage, a GitLab implicit default.
	SourceImplicit = "implicit"
)

var sourceRank = map[string]int{SourceOwn: 0, SourceInclude: 1, SourceExtends: 2, SourceReference: 3, SourceInjected: 4,
	SourceDefault: 5, SourceVariables: 6, SourceImplicit: 7}

// AddComposed lists, after the keys written in the merged job, the keys the
// entry stage adds to it: from job (the job's composed value), each key the
// merged job does not have whose value is inherited from default: or is a
// GitLab implicit default, and from received (keyword.ReceivedVariables'
// list of {key, value, ...}) each global variable the job receives and does
// not set. Within a source, keys are sorted by name. Values the entry stage
// reshapes from what the job wrote (its name) are not listed, but a scalar
// the job wrote that its entry turns into a map (image, a services item) is
// shown in its composed form.
func (t *JobTrace) AddComposed(job, received *tree.Node) {
	have := map[string]bool{}
	for _, gr := range t.Groups {
		for _, en := range gr.Entries {
			if segs := en.Key.Segments(); len(segs) > 0 && !segs[0].IsIndex() {
				have[segs[0].Key()] = true
			}
		}
	}
	var added []Entry
	var sources []string
	add := func(source string, key prov.Path, v *tree.Node) {
		added = append(added, Entry{Path: t.Path.Join(key), Key: key, Kind: v.Kind().String(), Value: valueText(v),
			Enclosing: []Enclosing{}, Derived: t.graph.describe(v.Derivation())})
		sources = append(sources, source)
	}
	if job != nil && job.Kind() == tree.KindMap {
		// A scalar the job wrote that its entry reshapes (image: x as
		// {name: x}, a services item) is shown as composed, with its normalize.
		for gi := range t.Groups {
			for ei, en := range t.Groups[gi].Entries {
				if en.Kind == tree.KindMap.String() || en.Kind == tree.KindSeq.String() {
					continue
				}
				if c, ok := tree.Lookup(job, en.Key); ok && c.Kind() == tree.KindMap && c.Derivation().Op() == prov.OpNormalize {
					en.Kind, en.Value, en.Derived = c.Kind().String(), valueText(c), t.graph.describe(c.Derivation())
					t.Groups[gi].Entries[ei] = en
				}
			}
		}
		for k, v := range job.Map().All() {
			if name := tree.KeyString(k); !have[name] {
				if src := addedSource(v.Derivation()); src == SourceDefault || src == SourceImplicit {
					add(src, prov.KeyPath(name), v)
				}
			}
		}
	}
	if received != nil && received.Kind() == tree.KindSeq {
		for _, it := range received.ItemSlice() {
			k, _ := it.Get("key")
			v, _ := it.Get("value")
			if k == nil || v == nil || len(it.Derivation().Shadowed()) > 0 || addedSource(it.Derivation()) != SourceVariables {
				continue // the job's own variable
			}
			if key := prov.KeyPath("variables").Key(tree.KeyString(k)); !t.has(key) {
				add(SourceVariables, key, v.WithDerivation(it.Derivation()))
			}
		}
	}
	for _, src := range []string{SourceDefault, SourceVariables, SourceImplicit} {
		gr := Group{Source: src, Chain: []ExtendsLink{}, Entries: []Entry{}}
		for i, en := range added {
			if sources[i] == src {
				gr.Entries = append(gr.Entries, en)
			}
		}
		sort.SliceStable(gr.Entries, func(a, b int) bool { return gr.Entries[a].Key.Dotted() < gr.Entries[b].Key.Dotted() })
		if len(gr.Entries) > 0 {
			t.Groups = append(t.Groups, gr)
		}
	}
}

// has reports whether the trace lists the leaf at key or one below it.
func (t *JobTrace) has(key prov.Path) bool {
	for _, gr := range t.Groups {
		for _, en := range gr.Entries {
			if en.Key.Dotted() == key.Dotted() || strings.HasPrefix(en.Key.Dotted(), key.Dotted()+".") {
				return true
			}
		}
	}
	return false
}

// addedSource is the source of a value the entry stage added: the outermost
// default, inherit-variables or inject operation, looking through joins and
// single-input steps; "" when the value comes from what was written.
func addedSource(d *prov.Derivation) string {
	for d != nil {
		switch d.Op() {
		case prov.OpDefault:
			return SourceDefault
		case prov.OpInheritVariables:
			return SourceVariables
		case prov.OpInject:
			return SourceImplicit
		case prov.OpParse:
			return ""
		}
		if len(d.Inputs()) == 0 {
			return ""
		}
		d = d.Inputs()[0]
	}
	return ""
}

// JobTrace is every leaf of one job with its history, grouped by source.
type JobTrace struct {
	// Job is the job name; Path its path.
	Job  string    `json:"job"`
	Path prov.Path `json:"path"`
	// Pos is the position of the job's key, nil when unknown.
	Pos *Position `json:"pos"`
	// Includes is the include chain of the job key's document.
	Includes []ChainLink `json:"includes"`
	// Groups are the leaves grouped by source: own document first, then
	// each other document (by document ID), each extends chain, each
	// reference target, then synthesised values; within a source, groups
	// and entries keep the job's key order.
	Groups []Group `json:"groups"`
	// Expanded says, for a job the normaliser generated from parallel, what
	// it was generated from; nil (and absent from the JSON) for a job as written.
	Expanded *Expansion `json:"expanded,omitempty"`

	graph *Graph
}

// Expansion is the matrix-expand step of a generated job.
type Expansion struct {
	// From is the original job's name ("" when unknown) and Pos where its
	// value was written.
	From string    `json:"from"`
	Pos  *Position `json:"pos"`
	// Instance of Total, as in GitLab's "build 2/5".
	Instance int `json:"instance"`
	Total    int `json:"total"`
	// Row is where the matrix row was written and Combination its variables
	// for this instance, NAME=VALUE; nil and empty for parallel: N.
	Row         *Position `json:"row"`
	Combination []string  `json:"combination"`
}

// expansion reads the job's matrix-expand derivation (inputs: the original
// job, the matrix row), nil for any other job.
func (g *Graph) expansion(job *tree.Node) *Expansion {
	d := job.Derivation()
	det, ok := d.Detail().(prov.MatrixExpandDetail)
	if !ok {
		return nil
	}
	x := &Expansion{Instance: det.Instance, Total: det.Total, Combination: []string{}}
	if in := d.Inputs(); len(in) > 0 {
		x.Pos = g.derivPos(in[0])
		if len(det.Row) > 0 && len(in) > 1 {
			x.Row = g.derivPos(in[1])
		}
	}
	for _, v := range det.Row {
		x.Combination = append(x.Combination, v.Name+"="+v.Value)
	}
	// The generated name overrides the original job's.
	if name, ok := job.Get("name"); ok {
		for _, s := range name.Derivation().Shadowed() {
			x.From = lexemeOf(s)
		}
	}
	return x
}

// Group is the leaves of a job that come from one source.
type Group struct {
	// Source is one of the Source* constants.
	Source string `json:"source"`
	// File names the document, for own and include groups.
	File string `json:"file"`
	// Doc is that document's ID (0 for other sources).
	Doc prov.DocID `json:"doc"`
	// Chain is, for an extends group, the chain from the job to the base
	// that supplied the values (the outermost extends step).
	Chain []ExtendsLink `json:"chain"`
	// Base is, for an extends group, the base that supplied the values.
	Base string `json:"base"`
	// Target is, for a reference group, the referenced path (dotted); Tag
	// the position of the !reference tag.
	Target string    `json:"target"`
	Tag    *Position `json:"tag"`
	// Entries are the leaves, in the job's key order.
	Entries []Entry `json:"entries"`
}

// Entry is one leaf of a job.
type Entry struct {
	// Path is the leaf's full path; Key its path relative to the job.
	Path prov.Path `json:"path"`
	Key  prov.Path `json:"key"`
	Kind string    `json:"kind"`
	// Value is the leaf in Ruby's inspect form.
	Value string `json:"value"`
	// Enclosing are the !reference and alias steps of the collections
	// enclosing the leaf, nearest first.
	Enclosing []Enclosing `json:"enclosing"`
	Derived
}

// Trace lists every leaf of the top-level entry job under root (scalars,
// references and empty collections, tree.Leaves) with its history, grouped by
// the source it comes from. The error is a *NotFoundError (Job set) when root
// has no such entry or its value is not a mapping.
func Trace(root *tree.Node, g *Graph, job string) (*JobTrace, error) {
	var jobNode, jobKey *tree.Node
	if root != nil && root.Kind() == tree.KindMap {
		for k, v := range root.Map().All() {
			if tree.KeyString(k) == job && v.Kind() == tree.KindMap {
				jobKey, jobNode = k, v
				break
			}
		}
	}
	if jobNode == nil {
		e := &NotFoundError{Input: job, Job: true, Missing: job, Candidates: []string{}}
		if root != nil {
			nf := notFound(prov.Path{}, root, []comp{{text: job, index: -1}}, "")
			e.Nearest, e.Candidates, e.Container = nf.Nearest, nf.Candidates, nf.Container
		}
		return nil, e
	}
	jp := prov.KeyPath(job)
	t := &JobTrace{Job: job, Path: jp, Pos: g.Position(jobKey.Span()), Includes: []ChainLink{}, Groups: []Group{}, Expanded: g.expansion(jobNode), graph: g}
	ownDoc, hasOwn := prov.DocID(0), false
	if t.Pos != nil {
		ownDoc, hasOwn = t.Pos.Doc, true
		t.Includes = g.IncludeChain(ownDoc)
	} else if o := jobNode.Derivation().Origins(); len(o) > 0 {
		if sp, ok := o[0].Pos(); ok {
			ownDoc, hasOwn = sp.Doc(), true
		}
	}

	index := map[string]int{}
	for _, l := range tree.Leaves(jobNode) {
		full := jp.Join(l.Path)
		enc := g.enclosing(root, full)
		grp := classify(g, l.Node.Derivation(), ownDoc, hasOwn)
		for _, x := range enc {
			if x.Op == prov.OpReference.String() {
				grp = Group{Source: SourceReference, Chain: []ExtendsLink{}, Target: x.Target, Tag: x.Tag}
				break
			}
		}
		id := grp.id()
		i, ok := index[id]
		if !ok {
			i = len(t.Groups)
			index[id] = i
			grp.Entries = []Entry{}
			t.Groups = append(t.Groups, grp)
		}
		t.Groups[i].Entries = append(t.Groups[i].Entries, Entry{
			Path: full, Key: l.Path, Kind: l.Node.Kind().String(), Value: valueText(l.Node), Enclosing: enc,
			Derived: g.describe(l.Node.Derivation()),
		})
	}
	sort.SliceStable(t.Groups, func(a, b int) bool {
		ga, gb := t.Groups[a], t.Groups[b]
		if ga.Source != gb.Source {
			return sourceRank[ga.Source] < sourceRank[gb.Source]
		}
		if ga.Source == SourceInclude {
			return ga.Doc < gb.Doc
		}
		return false
	})
	return t, nil
}

// id identifies a group for merging entries into it.
func (gr Group) id() string {
	parts := []string{gr.Source, gr.File, gr.Base, gr.Target}
	for _, l := range gr.Chain {
		parts = append(parts, l.Name)
		if l.Pos != nil {
			parts = append(parts, l.Pos.String())
		}
	}
	if gr.Tag != nil {
		parts = append(parts, gr.Tag.String())
	}
	return strings.Join(parts, "\x00")
}

// classify finds the source of a value (whose enclosing collections hold no
// !reference: the caller checks those first) from the outermost operation that
// says where it came from: a reference, an extends, a synthesis, or else the
// document its first origin was written in. Joins, overrides, aliases, coercions
// and flattening are looked through (first input).
func classify(g *Graph, d *prov.Derivation, own prov.DocID, hasOwn bool) Group {
	for d != nil {
		switch op := d.Op(); {
		case d.IsJoin():
		case op == prov.OpInject || op == prov.OpPolicyInject:
			return Group{Source: SourceInjected, Chain: []ExtendsLink{}}
		case op == prov.OpReference:
			gr := Group{Source: SourceReference, Chain: []ExtendsLink{}}
			if det, ok := d.Detail().(prov.ReferenceDetail); ok {
				gr.Target = det.Target.Dotted()
				gr.Tag = g.Position(det.Tag)
			}
			return gr
		case op == prov.OpExtends:
			s := g.step(d, 0)
			gr := Group{Source: SourceExtends, Chain: s.Chain}
			if len(s.Chain) > 0 {
				gr.Base = s.Chain[len(s.Chain)-1].Name
			}
			return gr
		case op == prov.OpParse:
			sp, _ := d.Pos()
			gr := Group{Source: SourceInclude, Doc: sp.Doc(), File: g.Name(sp.Doc()), Chain: []ExtendsLink{}}
			if hasOwn && sp.Doc() == own {
				gr.Source = SourceOwn
			}
			return gr
		}
		if len(d.Inputs()) == 0 {
			break
		}
		d = d.Inputs()[0]
	}
	return Group{Source: SourceInjected, Chain: []ExtendsLink{}}
}

// JSON returns the trace as indented JSON with a trailing newline.
func (t *JobTrace) JSON() ([]byte, error) { return marshal(t) }
