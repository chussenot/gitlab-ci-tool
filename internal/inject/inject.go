// Package inject is stage 5b: it applies a recorded injection file, the
// server-side content (required pipeline templates, pipeline execution
// policies) that a GitLab server adds and no repository holds
// (docs/explanation/architecture.md §3).
//
// The logic that combines these in GitLab is EE code, which the project does
// not read, and no recording of it exists. The merge here is the tool's own
// rule for the file and is NOT verified against GitLab: injections apply in
// file order; maps merge recursively, the project's keys keeping their order;
// otherwise "over" takes the injected value and "under" keeps the project's.
//
// It is layer L2 and imports only lower layers.
package inject

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// Schema is the injection file's schema field.
const Schema = "gitlab-ci-tool/injections/v1"

// The merge rules of a file.
const (
	Over  = "over"  // the injected value wins
	Under = "under" // the project's value wins
)

var kinds = []string{"required_template", "execution_policy"}

// Injection is one entry of an injection file, loaded and checked.
type Injection struct {
	// Kind is required_template or execution_policy; a label only.
	Kind string
	// Source is the user's name for where the content came from.
	Source string
	// Merge is Over or Under.
	Merge string
	// Bytes is the content as written.
	Bytes []byte

	// root is the content; every node carries deriv and no position.
	root  *tree.Node
	deriv *prov.Derivation
}

// Label is what the derivations and documents call the injection.
func (i Injection) Label() string { return i.Kind + ": " + i.Source }

// Parse reads an injection file. Every error names the field at fault. prof
// gives the YAML limits.
func Parse(data []byte, prof gitlabversion.Profile) ([]Injection, error) {
	var f struct {
		Schema     string `json:"schema"`
		Injections []struct {
			Kind    string `json:"kind"`
			Source  string `json:"source"`
			Merge   string `json:"merge"`
			Content string `json:"content"`
		} `json:"injections"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("more than one JSON value")
	}
	if err := evalctx.CheckNames(data); err != nil {
		return nil, err
	}
	if f.Schema != Schema {
		return nil, fmt.Errorf("field \"schema\": want %q", Schema)
	}
	if len(f.Injections) == 0 {
		return nil, errors.New("field \"injections\": want at least one injection")
	}
	out := make([]Injection, len(f.Injections))
	for n, e := range f.Injections {
		bad := func(field, format string, args ...any) error {
			return fmt.Errorf("field \"injections[%d].%s\": %s", n, field, fmt.Sprintf(format, args...))
		}
		switch {
		case !slices.Contains(kinds, e.Kind):
			return nil, bad("kind", "want %s", strings.Join(kinds, " or "))
		case strings.TrimSpace(e.Source) == "":
			return nil, bad("source", "want a label")
		case e.Merge != Over && e.Merge != Under:
			return nil, bad("merge", "want %s or %s", Over, Under)
		}
		in := Injection{Kind: e.Kind, Source: e.Source, Merge: e.Merge, Bytes: []byte(e.Content)}
		root, err := load(in.Bytes, prof)
		if err != nil {
			return nil, bad("content", "%v", err)
		}
		in.deriv = prov.PolicyInject(prov.PolicyInjectDetail{Fixture: in.Label()})
		in.root = rebuild(root, in.deriv, map[*tree.Node]*tree.Node{})
		out[n] = in
	}
	return out, nil
}

// load reads content as one YAML mapping and refuses what stages 2 to 4, which
// have run by stage 5b, would have expanded.
func load(content []byte, prof gitlabversion.Profile) (*tree.Node, error) {
	header, root, ds := yamlx.LoadUninterpolated(&source.Document{Kind: source.KindInjected, Bytes: content}, prof)
	for _, d := range ds {
		if d.Severity == diag.SeverityError {
			return nil, errors.New(d.Message)
		}
	}
	switch {
	case header != nil:
		return nil, errors.New("a spec: header is not supported")
	case root == nil || root.Kind() != tree.KindMap || root.Len() == 0:
		return nil, errors.New("want a YAML mapping that is not empty")
	}
	for k, v := range root.Map().All() {
		name := tree.KeyString(k)
		if name == "include" {
			return nil, errors.New("include is not supported")
		}
		if v.Kind() == tree.KindMap {
			if _, ok := v.Get("extends"); ok {
				return nil, fmt.Errorf("%s: extends is not supported", name)
			}
		}
	}
	if hasRef(root, map[*tree.Node]bool{}) {
		return nil, errors.New("!reference is not supported")
	}
	return root, nil
}

func hasRef(n *tree.Node, seen map[*tree.Node]bool) bool {
	v := n.Resolve()
	if seen[v] {
		return false
	}
	seen[v] = true
	switch v.Kind() {
	case tree.KindRef:
		return true
	case tree.KindSeq:
		for _, it := range v.Items() {
			if hasRef(it, seen) {
				return true
			}
		}
	case tree.KindMap:
		for k, val := range v.Map().All() {
			if hasRef(k, seen) || hasRef(val, seen) {
				return true
			}
		}
	}
	return false
}

// rebuild returns n with no position and the derivation d on every node: a
// recorded value was not written in any file of the repository. Aliases are
// expanded to their (shared) target.
func rebuild(n *tree.Node, d *prov.Derivation, memo map[*tree.Node]*tree.Node) *tree.Node {
	v := n.Resolve()
	if out, ok := memo[v]; ok {
		return out
	}
	m := tree.Meta{Tag: v.Tag(), Style: v.Style(), Deriv: d}
	var out *tree.Node
	switch v.Kind() {
	case tree.KindNull:
		out = tree.NewNull(m)
	case tree.KindBool:
		b, _ := v.Bool()
		out = tree.NewBool(b, m)
	case tree.KindInt:
		if v.IsBig() {
			i, _ := v.BigInt()
			out = tree.NewBigInt(i, m)
		} else {
			i, _ := v.Int()
			out = tree.NewInt(i, m)
		}
	case tree.KindFloat:
		f, _ := v.Float()
		out = tree.NewFloat(f, m)
	case tree.KindStr:
		s, _ := v.Str()
		out = tree.NewStr(s, m)
	case tree.KindSym:
		out = tree.ToSym(v, m)
	case tree.KindBytes:
		b, _ := v.Bytes()
		out = tree.NewBytes(b, m)
	case tree.KindTmpl:
		s, _ := v.Tmpl()
		out = tree.NewTmpl(s, m)
	case tree.KindSeq:
		items := v.ItemSlice()
		for i := range items {
			items[i] = rebuild(items[i], d, memo)
		}
		out = tree.NewSeq(items, m)
	case tree.KindMap:
		b := tree.NewMapBuilder(v.Len())
		for k, val := range v.Map().All() {
			b.Set(rebuild(k, d, memo), rebuild(val, d, memo))
		}
		out = b.Node(m)
	default: // load refuses !reference
		panic("inject: unexpected " + v.Kind().String())
	}
	memo[v] = out
	return out
}

// Apply returns root with the injections applied in order. docs[i] is the
// document registered for injections[i], which the override derivations name.
// A root that is not a map is returned unchanged (stage 6 refuses it).
//
// A map that receives keys keeps its derivation: its new entries say they were
// injected. A replaced value is an override (cause policy-inject).
func Apply(root *tree.Node, injections []Injection, docs []prov.DocID) *tree.Node {
	if root == nil || root.Kind() != tree.KindMap {
		return root
	}
	byDeriv := map[*prov.Derivation]prov.DocID{}
	for i, in := range injections {
		byDeriv[in.deriv] = docs[i]
	}
	opts := tree.MergeOptions{Stage: prov.StageInjected, Cause: prov.OpPolicyInject, Edge: -1,
		DocOf: func(n *tree.Node) prov.DocID {
			if sp := n.Span(); sp.IsValid() {
				return sp.Doc()
			}
			for _, o := range n.Derivation().Origins() {
				if id, ok := byDeriv[o]; ok {
					return id
				}
				if sp, ok := o.Pos(); ok {
					return sp.Doc()
				}
			}
			return 0
		}}
	for _, in := range injections {
		before := root
		root = merge(root, in.root, in.Merge == Under, opts)
		if _, ok := in.root.Get("stages"); ok {
			root = wrapStages(before, root, in.deriv)
		}
	}
	return root
}

func merge(cur, add *tree.Node, under bool, opts tree.MergeOptions) *tree.Node {
	if cur.Kind() != tree.KindMap || add.Kind() != tree.KindMap {
		if under {
			return tree.DeepMerge(add, cur, opts)
		}
		return tree.DeepMerge(cur, add, opts)
	}
	b := cur.Map().Builder()
	for k, v := range add.Map().All() {
		if e, ok := cur.Map().Entry(k); ok {
			b.Set(e.Key, merge(e.Value, v, under, opts))
		} else {
			b.Set(k, v)
		}
	}
	return cur.Resolve().WithMap(b.Freeze()).WithDerivation(cur.Derivation())
}

// wrapStages puts .pre and .post back around a stages: list an injection
// changed, as stage 5 does for the project's own, reusing stage 5's nodes.
func wrapStages(before, root *tree.Node, d *prov.Derivation) *tree.Node {
	old, _ := before.Get("stages")
	stages, ok := root.Get("stages")
	if !ok || stages == old || stages.Kind() != tree.KindSeq || stages.Len() == 0 {
		return root
	}
	pre := tree.NewStr(".pre", tree.Meta{Deriv: d})
	post := tree.NewStr(".post", tree.Meta{Deriv: d})
	if old != nil && old.Kind() == tree.KindSeq && old.Len() > 1 {
		if first := old.Item(0); isStr(first, ".pre") {
			pre = first
		}
		if last := old.Item(old.Len() - 1); isStr(last, ".post") {
			post = last
		}
	}
	items := []*tree.Node{pre}
	for _, it := range stages.Items() {
		if !isStr(it, ".pre") && !isStr(it, ".post") {
			items = append(items, it)
		}
	}
	items = append(items, post)
	b := root.Map().Builder()
	for k := range root.Map().All() {
		if tree.KeyString(k) == "stages" {
			b.Set(k, stages.WithItems(items))
		}
	}
	return root.WithMap(b.Freeze())
}

func isStr(n *tree.Node, want string) bool {
	s, ok := n.Str()
	return ok && s == want
}
