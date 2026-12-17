package yamlx

// Building tree nodes with their spans and derivations.

import (
	"math/big"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// locator maps libyaml marks of the parsed text to document positions.
type locator struct {
	doc prov.DocID
	// body is the text libyaml parsed: the piece less a stripped BOM.
	body []byte
	// markPos, when set, replaces the default mapping (Options.MarkPos).
	markPos func(libyaml.Mark) prov.Pos
	// baseOffset, baseLine and baseCol are the document position of the
	// piece's first byte (1-based line and column).
	baseOffset, baseLine, baseCol int
	// bomLen is the length of the BOM stripped before parsing (0 or 3);
	// bomCols the columns it occupies in the document (a BOM at offset 0
	// occupies none, as prov.PosOf counts it).
	bomLen, bomCols int
}

func (l *locator) pos(m libyaml.Mark) prov.Pos {
	if l.markPos != nil {
		p := l.markPos(m)
		p.Doc = l.doc
		return p
	}
	col := m.Column + 1
	if m.Line == 0 {
		col = l.baseCol + l.bomCols + m.Column
	}
	return prov.Pos{Doc: l.doc, Line: int32(l.baseLine + m.Line), Col: int32(col), Offset: int32(l.baseOffset + l.bomLen + m.Offset)}
}

func (l *locator) span(start, end libyaml.Mark) prov.Span {
	return prov.Span{Start: l.pos(start), End: l.pos(end)}
}

// offsetMark returns the libyaml mark of byte offset off of the body.
func (l *locator) offsetMark(off int) libyaml.Mark {
	p := prov.PosOf(0, l.body, off)
	return libyaml.Mark{Line: int(p.Line) - 1, Column: int(p.Col) - 1, Offset: int(p.Offset)}
}

// tagForKind is the YAML tag of a value of kind k, in short form.
func tagForKind(k tree.Kind) string {
	switch k {
	case tree.KindNull:
		return "!!null"
	case tree.KindBool:
		return "!!bool"
	case tree.KindInt:
		return "!!int"
	case tree.KindFloat:
		return "!!float"
	case tree.KindSym:
		return "!ruby/symbol"
	case tree.KindBytes:
		return "!!binary"
	case tree.KindSeq:
		return "!!seq"
	case tree.KindMap:
		return "!!map"
	}
	return "!!str"
}

// parseDeriv is the OpParse derivation of n, read as resolved tag tag.
func (c *constructor) parseDeriv(n *ynode, tag string) *prov.Derivation {
	explicit := n.tag != ""
	if explicit {
		tag = shortTag(n.tag)
	}
	lex := ""
	if n.isScalar() {
		lex = c.lexeme(n)
	}
	return prov.Parse(c.span(n), prov.ParseDetail{Lexeme: lex, Style: n.style, Tag: tag, Explicit: explicit})
}

// textNode is a String holding s, read from scalar n.
func (c *constructor) textNode(n *ynode, s string) *tree.Node {
	return tree.NewStr(s, tree.Meta{Span: c.span(n), Tag: shortTag(n.tag), Style: n.style, Deriv: c.parseDeriv(n, "!!str")})
}

// tokenNode is the value tok read from scalar n: a parse derivation, plus a
// coerce derivation when the text was converted.
func (c *constructor) tokenNode(n *ynode, tok token) *tree.Node {
	sp := c.span(n)
	resolved := tagForKind(tok.kind)
	d := c.parseDeriv(n, resolved)
	if tok.rule != "" {
		d = prov.New(prov.Spec{
			Op: prov.OpCoerce, Pos: spanPtr(sp), Inputs: []*prov.Derivation{d},
			Detail: prov.CoerceDetail{Lexeme: n.value, Rule: tok.rule, Tag: resolved},
		})
	}
	m := tree.Meta{Span: sp, Tag: shortTag(n.tag), Style: n.style, Deriv: d}
	switch tok.kind {
	case tree.KindNull:
		return tree.NewNull(m)
	case tree.KindBool:
		return tree.NewBool(tok.b, m)
	case tree.KindInt:
		if tok.i.IsInt64() {
			return tree.NewInt(tok.i.Int64(), m)
		}
		return tree.NewBigInt(new(big.Int).Set(tok.i), m)
	case tree.KindFloat:
		return tree.NewFloat(tok.f, m)
	case tree.KindSym:
		return tree.NewSym(tok.s, m)
	case tree.KindBytes:
		return tree.NewBytes([]byte(tok.s), m)
	}
	return tree.NewStr(tok.s, m)
}

// collMeta is the Meta of collection n, read as resolved tag tag.
func (c *constructor) collMeta(n *ynode, tag string) tree.Meta {
	return tree.Meta{Span: c.span(n), Tag: shortTag(n.tag), Style: n.style, Deriv: c.parseDeriv(n, tag)}
}

// refNode is the Reference n builds, holding payload.
func (c *constructor) refNode(n *ynode, payload *tree.Node) *tree.Node {
	return tree.NewRef(payload, tree.Meta{Span: c.span(n), Tag: shortTag(n.tag), Style: n.style, Deriv: c.parseDeriv(n, tagReference)})
}

// lexeme returns scalar n's text as written: its source, less the node's
// properties (anchor and tag), its quotes, or a block scalar's header line.
func (c *constructor) lexeme(n *ynode) string {
	body := c.l.body
	s, e := n.start.Offset, n.end.Offset
	if s < 0 || e > len(body) || s > e {
		return n.value
	}
	src := string(body[s:e])
	src = skipProperties(src)
	switch n.style {
	case prov.StyleSingleQuoted, prov.StyleDoubleQuoted:
		if len(src) >= 2 {
			return src[1 : len(src)-1]
		}
	case prov.StyleLiteral, prov.StyleFolded:
		if i := strings.IndexAny(src, "\r\n"); i >= 0 {
			src = src[i:]
			return strings.TrimLeft(src, "\r\n")
		}
		return ""
	}
	return src
}

// skipProperties drops leading "&anchor" and "!tag" properties, with the
// white space, line breaks and comments that follow them.
func skipProperties(src string) string {
	for {
		switch {
		case strings.HasPrefix(src, "!<"):
			i := strings.IndexByte(src, '>')
			if i < 0 {
				return ""
			}
			src = src[i+1:]
		case strings.HasPrefix(src, "&"), strings.HasPrefix(src, "!"):
			i := strings.IndexAny(src, " \t\r\n")
			if i < 0 {
				return ""
			}
			src = src[i:]
		default:
			return src
		}
		for {
			src = strings.TrimLeft(src, " \t\r\n")
			if !strings.HasPrefix(src, "#") {
				break
			}
			i := strings.IndexAny(src, "\r\n")
			if i < 0 {
				return ""
			}
			src = src[i:]
		}
	}
}
