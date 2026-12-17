package include_test

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// fakeLoader stands in for the YAML layer (internal/yamlx), which is written
// separately: it builds a symbolised tree from libyaml's events with just
// enough YAML 1.1 resolution for the test cases (null, booleans, integers,
// strings), reports Psych's syntax error message, and reports a non-mapping
// root as GitLab does. It reads the first document only.
type fakeLoader struct{}

func (fakeLoader) Load(doc *source.Document) (*tree.Node, []diag.Diagnostic) {
	b := &builder{doc: doc.ID, p: libyaml.NewParser(doc.Bytes), anchors: map[string]*tree.Node{}}
	root, err := b.stream()
	if err != nil {
		var le *libyaml.Error
		if errors.As(err, &le) {
			pos := prov.Pos{Doc: doc.ID, Line: int32(le.PsychLine()), Col: int32(le.PsychColumn())}
			sp := prov.PointSpan(pos)
			return nil, []diag.Diagnostic{diag.New(diag.YAMLSyntax, prov.Path{}, &sp).WithGitLab(le.PsychMessage("<unknown>"))}
		}
		return nil, []diag.Diagnostic{diag.Internal(prov.StageLoaded, err)}
	}
	if root != nil && root.Kind() != tree.KindMap && !blank(root) {
		return nil, []diag.Diagnostic{diag.New(diag.YAMLInvalidFormat, prov.Path{}, nil).WithGitLab("Invalid configuration format")}
	}
	return root, nil
}

// blank is the part of Ruby's blank? MultiDocYaml's reject_empty sees.
func blank(n *tree.Node) bool {
	switch n.Kind() {
	case tree.KindNull:
		return true
	case tree.KindBool:
		v, _ := n.Bool()
		return !v
	case tree.KindStr:
		s, _ := n.Str()
		return strings.TrimSpace(s) == ""
	case tree.KindSeq, tree.KindMap:
		return n.Len() == 0
	}
	return false
}

type builder struct {
	doc     prov.DocID
	p       *libyaml.Parser
	anchors map[string]*tree.Node
	peeked  *libyaml.Event
}

func (b *builder) next() (libyaml.Event, error) {
	if b.peeked != nil {
		ev := *b.peeked
		b.peeked = nil
		return ev, nil
	}
	return b.p.Next()
}

func (b *builder) pos(m libyaml.Mark) prov.Pos {
	return prov.Pos{Doc: b.doc, Line: int32(m.Line + 1), Col: int32(m.Column + 1), Offset: int32(m.Offset)}
}

func (b *builder) span(ev libyaml.Event) prov.Span {
	return prov.SpanOf(b.pos(ev.Start), b.pos(ev.End))
}

// stream reads the stream and returns the first document's root, or nil for
// an empty stream.
func (b *builder) stream() (*tree.Node, error) {
	if _, err := b.next(); err != nil { // StreamStart
		return nil, err
	}
	ev, err := b.next()
	if err != nil {
		return nil, err
	}
	if ev.Type == libyaml.StreamEnd {
		return nil, nil
	}
	root, err := b.node()
	if err != nil {
		return nil, err
	}
	// Drain the rest, so a syntax error later in the stream is reported.
	for {
		ev, err := b.next()
		if err != nil {
			return nil, err
		}
		if ev.Type == libyaml.StreamEnd {
			return root, nil
		}
	}
}

var intRE = regexp.MustCompile(`^[-+]?[0-9]+$`)

func (b *builder) node() (*tree.Node, error) {
	ev, err := b.next()
	if err != nil {
		return nil, err
	}
	sp := b.span(ev)
	var n *tree.Node
	switch ev.Type {
	case libyaml.Alias:
		target, ok := b.anchors[ev.Anchor]
		if !ok {
			return nil, errors.New("unknown alias " + ev.Anchor)
		}
		return tree.NewAlias(target, sp, ev.Anchor), nil
	case libyaml.Scalar:
		style := prov.StylePlain
		switch ev.ScalarStyle {
		case libyaml.SingleQuotedStyle:
			style = prov.StyleSingleQuoted
		case libyaml.DoubleQuotedStyle:
			style = prov.StyleDoubleQuoted
		case libyaml.LiteralStyle:
			style = prov.StyleLiteral
		case libyaml.FoldedStyle:
			style = prov.StyleFolded
		}
		meta := func(tag string) tree.Meta {
			return tree.Meta{Span: sp, Style: style, Deriv: prov.Parse(sp, prov.ParseDetail{Lexeme: ev.Value, Style: style, Tag: tag})}
		}
		v := ev.Value
		switch {
		case style != prov.StylePlain:
			n = tree.NewStr(v, meta("!!str"))
		case v == "" || v == "~" || v == "null" || v == "Null" || v == "NULL":
			n = tree.NewNull(meta("!!null"))
		case v == "true" || v == "True" || v == "TRUE":
			n = tree.NewBool(true, meta("!!bool"))
		case v == "false" || v == "False" || v == "FALSE":
			n = tree.NewBool(false, meta("!!bool"))
		case intRE.MatchString(v):
			i, _ := strconv.ParseInt(v, 10, 64)
			n = tree.NewInt(i, meta("!!int"))
		default:
			n = tree.NewStr(v, meta("!!str"))
		}
	case libyaml.SequenceStart:
		var items []*tree.Node
		for {
			ev2, err := b.next()
			if err != nil {
				return nil, err
			}
			if ev2.Type == libyaml.SequenceEnd {
				sp = prov.SpanOf(sp.Start, b.pos(ev2.End))
				break
			}
			b.peeked = &ev2
			it, err := b.node()
			if err != nil {
				return nil, err
			}
			items = append(items, it)
		}
		n = tree.NewSeq(items, tree.Meta{Span: sp, Style: collStyle(ev), Deriv: prov.Parse(sp, prov.ParseDetail{Style: collStyle(ev), Tag: "!!seq"})})
	case libyaml.MappingStart:
		mb := tree.NewMapBuilder(4)
		for {
			ev2, err := b.next()
			if err != nil {
				return nil, err
			}
			if ev2.Type == libyaml.MappingEnd {
				sp = prov.SpanOf(sp.Start, b.pos(ev2.End))
				break
			}
			b.peeked = &ev2
			k, err := b.node()
			if err != nil {
				return nil, err
			}
			if s, ok := k.Str(); ok {
				// deep_symbolize_keys
				k = tree.NewSym(s, tree.Meta{Span: k.Span(), Style: k.Style(), Deriv: k.Derivation()})
			}
			v, err := b.node()
			if err != nil {
				return nil, err
			}
			mb.Set(k, v)
		}
		n = mb.Node(tree.Meta{Span: sp, Style: collStyle(ev), Deriv: prov.Parse(sp, prov.ParseDetail{Style: collStyle(ev), Tag: "!!map"})})
	default:
		return nil, errors.New("unexpected event " + ev.Type.String())
	}
	if ev.Anchor != "" {
		b.anchors[ev.Anchor] = n
	}
	return n, nil
}

func collStyle(ev libyaml.Event) prov.Style {
	if ev.CollectionStyle == libyaml.FlowStyle {
		return prov.StyleFlow
	}
	return prov.StyleBlock
}
