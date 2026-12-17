package explain

import (
	"encoding/json"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Explanation is the answer to "where does this value come from?" for one
// value of a final configuration.
type Explanation struct {
	// Path is the value's canonical path (dotted in JSON).
	Path prov.Path `json:"path"`
	// Pointer is Path as a JSON Pointer.
	Pointer string `json:"pointer"`
	// Kind is the value's tree.Kind name ("str", "seq", …).
	Kind string `json:"kind"`
	// Value is the final value in Ruby's inspect form ("golang:1.25" quoted,
	// ["docker"], {:a=>1}).
	Value string `json:"value"`
	// Enclosing are the !reference and alias steps of the collections
	// enclosing the value, nearest first.
	Enclosing []Enclosing `json:"enclosing"`
	// Derived holds the value's origins, steps and overrides.
	Derived

	deriv *prov.Derivation
	graph *Graph
}

// Explain answers for the value at path (any form Resolve accepts) under
// root, a configuration after any stage (normally merged). g names documents
// and gives include chains; it may be nil. The error is a *NotFoundError or
// a *SyntaxError.
func Explain(root *tree.Node, g *Graph, path string) (*Explanation, error) {
	p, n, err := Resolve(root, path)
	if err != nil {
		return nil, err
	}
	return OfNode(root, g, p, n), nil
}

// OfNode explains node n, found at path p under root (root is used
// for the enclosing steps; it may be nil).
func OfNode(root *tree.Node, g *Graph, p prov.Path, n *tree.Node) *Explanation {
	return &Explanation{
		Path: p, Pointer: p.JSONPointer(), Kind: n.Kind().String(), Value: valueText(n),
		Enclosing: g.enclosing(root, p),
		Derived:   g.describe(n.Derivation()), deriv: n.Derivation(), graph: g,
	}
}

// Derivation returns the value's derivation.
func (e *Explanation) Derivation() *prov.Derivation { return e.deriv }

// JSON returns the explanation as indented JSON with a trailing newline,
// in the form documented in the package comment.
func (e *Explanation) JSON() ([]byte, error) { return marshal(e) }

func marshal(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
