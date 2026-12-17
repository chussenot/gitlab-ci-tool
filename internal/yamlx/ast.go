package yamlx

// The node tree Psych's TreeBuilder makes from libyaml's events
// (psych/tree_builder.rb), for the first document of a stream only:
// Psych.parse returns as soon as the first document ends (psych.rb
// Psych.parse over parse_stream), so a later document is never read, its
// errors included.

import (
	"errors"
	"io"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// ynode is a Psych::Nodes node: Scalar, Sequence, Mapping or Alias.
type ynode struct {
	typ    libyaml.EventType // Scalar, SequenceStart, MappingStart or Alias
	tag    string            // expanded tag ("tag:yaml.org,2002:str", "!foo", "!"); "" when none
	anchor string            // the anchor, or for an Alias the name it refers to
	value  string            // Scalar value
	quoted bool              // Scalar: libyaml's quoted_implicit (Psych's `quoted`)
	style  prov.Style
	start  libyaml.Mark
	end    libyaml.Mark
	// children holds a Sequence's items and a Mapping's keys and values,
	// alternating. Psych gives a Scalar and an Alias no children (nil).
	children []*ynode
}

func (n *ynode) isScalar() bool { return n.typ == libyaml.Scalar }
func (n *ynode) isSeq() bool    { return n.typ == libyaml.SequenceStart }
func (n *ynode) isMap() bool    { return n.typ == libyaml.MappingStart }
func (n *ynode) isAlias() bool  { return n.typ == libyaml.Alias }

// parseFirstDocument parses body as Psych.parse does: it returns the root of
// the first document, or nil for a stream without documents (safe_load then
// returns nil), or libyaml's error.
func parseFirstDocument(body []byte) (*ynode, *libyaml.Error) {
	p := libyaml.NewParser(body)
	var stack []*ynode
	var root *ynode
	add := func(n *ynode) {
		if len(stack) == 0 {
			root = n
			return
		}
		top := stack[len(stack)-1]
		top.children = append(top.children, n)
	}
	for {
		ev, err := p.Next()
		if err != nil {
			var le *libyaml.Error
			if errors.As(err, &le) {
				return nil, le
			}
			if errors.Is(err, io.EOF) {
				return root, nil
			}
			return nil, &libyaml.Error{Kind: libyaml.Internal, Problem: err.Error(), ProblemValue: -1}
		}
		switch ev.Type {
		case libyaml.StreamEnd:
			return root, nil
		case libyaml.DocumentEnd:
			return root, nil
		case libyaml.Alias:
			add(&ynode{typ: libyaml.Alias, anchor: ev.Anchor, start: ev.Start, end: ev.End})
		case libyaml.Scalar:
			add(&ynode{
				typ: libyaml.Scalar, tag: ev.Tag, anchor: ev.Anchor, value: ev.Value,
				quoted: ev.QuotedImplicit, style: scalarStyle(ev.ScalarStyle), start: ev.Start, end: ev.End,
			})
		case libyaml.SequenceStart, libyaml.MappingStart:
			n := &ynode{typ: ev.Type, tag: ev.Tag, anchor: ev.Anchor, style: collectionStyle(ev.CollectionStyle), start: ev.Start, end: ev.End}
			add(n)
			stack = append(stack, n)
		case libyaml.SequenceEnd, libyaml.MappingEnd:
			top := stack[len(stack)-1]
			top.end = ev.End
			stack = stack[:len(stack)-1]
		}
	}
}

func scalarStyle(s libyaml.ScalarStyle) prov.Style {
	switch s {
	case libyaml.SingleQuotedStyle:
		return prov.StyleSingleQuoted
	case libyaml.DoubleQuotedStyle:
		return prov.StyleDoubleQuoted
	case libyaml.LiteralStyle:
		return prov.StyleLiteral
	case libyaml.FoldedStyle:
		return prov.StyleFolded
	}
	return prov.StylePlain
}

func collectionStyle(s libyaml.CollectionStyle) prov.Style {
	if s == libyaml.FlowStyle {
		return prov.StyleFlow
	}
	return prov.StyleBlock
}
