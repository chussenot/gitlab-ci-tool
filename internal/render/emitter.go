// Port of libyaml 0.2.5 src/emitter.c, the emitter Psych drives (not GitLab code).

package render

import (
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The emitter below is a port of the part of libyaml's emitter that Psych's
// to_yaml reaches: one document, block collections, flow only for empty
// collections, and the five scalar styles. Names and variable meanings follow
// emitter.c so the two can be read side by side. Psych's defaults apply: best
// indent 2, best width 80, line break "\n", unicode on, not canonical.

const (
	bestIndent = 2
	bestWidth  = 80
)

type scalarStyle uint8

const (
	styleAny scalarStyle = iota
	stylePlain
	styleSingle
	styleDouble
	styleLiteral
	styleFolded
)

// scalarEvent is a Psych scalar event: value, tag, the two implicit flags and
// the requested style.
type scalarEvent struct {
	value  string
	tag    string // "" for none
	plain  bool   // plain_implicit
	quoted bool   // quoted_implicit
	style  scalarStyle
}

// scalarData is yaml_emitter_t.scalar_data after analysis.
type scalarData struct {
	length              int // bytes
	multiline           bool
	flowPlainAllowed    bool
	blockPlainAllowed   bool
	singleQuotedAllowed bool
	blockAllowed        bool
	style               scalarStyle
}

type tagData struct {
	handle string
	suffix string
}

// node is what the emitter walks: a value already lowered to Psych's model.
type node struct {
	kind    nodeKind
	scalar  scalarEvent
	items   []*node // sequence items
	entries []entry // mapping entries

	// tag is the explicit tag of a collection ("!reference"); scalars carry
	// theirs in scalar.tag. Only the stage dump sets it.
	tag string
	// flow asks for flow style ("[a, b]"). Only the stage dump sets it; inside
	// a flow collection every collection is flow, as in libyaml.
	flow bool
	// src is the tree node a leaf (scalar, empty collection, !reference)
	// was lowered from, for the provenance annotation; nil elsewhere.
	src *tree.Node
}

type nodeKind uint8

const (
	nodeScalar nodeKind = iota
	nodeSeq
	nodeMap
)

type entry struct{ key, value *node }

type emitter struct {
	out []byte

	column     int
	whitespace bool
	indention  bool
	indent     int
	flowLevel  int
	openEnded  int

	sequenceContext  bool
	mappingContext   bool
	simpleKeyContext bool

	scalar scalarData
	tag    tagData

	// marks records where every leaf with a src was written (see mark).
	marks []mark
}

// mark is where the output for a leaf lies: [start, end) are byte offsets in
// out. block is true when the comment must go on the line where the leaf
// starts, because a comment at its last line would be part of it (a block
// scalar, a block collection under a !reference tag).
type mark struct {
	src        *tree.Node
	start, end int
	block      bool
}

func newEmitter() *emitter {
	return &emitter{indent: -1, whitespace: true, indention: true}
}

// emitDocument writes root as the single document of a stream, as
// Psych.dump(root) does, and returns the text.
func emitDocument(root *node) string {
	out, _ := emitDocumentMarks(root)
	return out
}

// emitDocumentMarks is emitDocument that also returns the marks of the leaves
// that have a src, in output order.
func emitDocumentMarks(root *node) (string, []mark) {
	e := newEmitter()
	// DOCUMENT-START, implicit false, first document.
	e.writeIndent()
	e.writeIndicator("---", true, false, false)
	e.emitNode(root, false, false, false)
	// DOCUMENT-END, implicit.
	e.writeIndent()
	if e.openEnded == 0 {
		e.openEnded = 1
	}
	// STREAM-END.
	if e.openEnded == 2 {
		e.writeIndicator("...", true, false, false)
		e.openEnded = 0
		e.writeIndent()
	}
	return string(e.out), e.marks
}

func (e *emitter) put(c byte) {
	e.out = append(e.out, c)
	e.column++
}

func (e *emitter) putBreak() {
	e.out = append(e.out, '\n')
	e.column = 0
}

// writeRune copies one character (WRITE); a character is one column.
func (e *emitter) writeRune(s string) {
	e.out = append(e.out, s...)
	e.column++
}

// writeBreak is WRITE_BREAK for the line break at the start of s.
func (e *emitter) writeBreak(s string) {
	if s[0] == '\n' {
		e.putBreak()
		return
	}
	e.out = append(e.out, s...)
	e.column = 0
}

func (e *emitter) increaseIndent(flow, indentless bool) (saved int) {
	saved = e.indent
	if e.indent < 0 {
		if flow {
			e.indent = bestIndent
		} else {
			e.indent = 0
		}
	} else if !indentless {
		e.indent += bestIndent
	}
	return saved
}

func (e *emitter) writeIndent() {
	indent := e.indent
	if indent < 0 {
		indent = 0
	}
	if !e.indention || e.column > indent || (e.column == indent && !e.whitespace) {
		e.putBreak()
	}
	for e.column < indent {
		e.put(' ')
	}
	e.whitespace = true
	e.indention = true
}

func (e *emitter) writeIndicator(ind string, needWhitespace, isWhitespace, isIndention bool) {
	if needWhitespace && !e.whitespace {
		e.put(' ')
	}
	e.out = append(e.out, ind...)
	e.column += utf8.RuneCountInString(ind)
	e.whitespace = isWhitespace
	e.indention = e.indention && isIndention
}

func (e *emitter) emitNode(n *node, sequence, mapping, simpleKey bool) {
	e.sequenceContext = sequence
	e.mappingContext = mapping
	e.simpleKeyContext = simpleKey
	start := len(e.out)
	block := false
	switch n.kind {
	case nodeScalar:
		e.emitScalar(n.scalar)
		block = e.scalar.style == styleLiteral || e.scalar.style == styleFolded
	case nodeSeq:
		e.emitSequence(n)
		block = !n.flow && e.flowLevel == 0
	case nodeMap:
		e.emitMapping(n)
		block = e.flowLevel == 0
	}
	if n.src != nil {
		e.marks = append(e.marks, mark{n.src, start, len(e.out), block})
	}
}

// tagOf sets e.tag from a collection's explicit tag, or clears it.
func (e *emitter) tagOf(n *node) {
	e.tag = tagData{}
	if n.tag != "" {
		e.analyzeTag(n.tag)
		e.processTag()
	}
}

func (e *emitter) emitScalar(ev scalarEvent) {
	e.analyzeEvent(ev)
	e.selectScalarStyle(ev)
	e.processTag()
	saved := e.increaseIndent(true, false)
	e.processScalar(ev.value)
	e.indent = saved
}

func (e *emitter) emitSequence(n *node) {
	e.tagOf(n)
	if len(n.items) == 0 {
		e.writeIndicator("[", true, true, false)
		saved := e.increaseIndent(true, false)
		e.indent = saved
		e.writeIndicator("]", false, false, false)
		return
	}
	if e.flowLevel > 0 || n.flow {
		// emit_flow_sequence_item.
		e.writeIndicator("[", true, true, false)
		saved := e.increaseIndent(true, false)
		e.flowLevel++
		for i, it := range n.items {
			if i > 0 {
				e.writeIndicator(",", false, false, false)
			}
			if e.column > bestWidth {
				e.writeIndent()
			}
			e.emitNode(it, true, false, false)
		}
		e.flowLevel--
		e.indent = saved
		e.writeIndicator("]", false, false, false)
		return
	}
	saved := e.increaseIndent(false, e.mappingContext && !e.indention)
	for _, it := range n.items {
		e.writeIndent()
		e.writeIndicator("-", true, false, true)
		e.emitNode(it, true, false, false)
	}
	e.indent = saved
}

func (e *emitter) emitMapping(n *node) {
	e.tagOf(n)
	if len(n.entries) == 0 {
		e.writeIndicator("{", true, true, false)
		saved := e.increaseIndent(true, false)
		e.indent = saved
		e.writeIndicator("}", false, false, false)
		return
	}
	if e.flowLevel > 0 {
		e.emitFlowMapping(n)
		return
	}
	saved := e.increaseIndent(false, false)
	for _, en := range n.entries {
		e.writeIndent()
		if en.key.kind == nodeScalar {
			// The key is a scalar, so its analysis is the one the simple-key
			// check reads.
			e.analyzeEvent(en.key.scalar)
		}
		if en.key.kind == nodeScalar && e.checkSimpleKey() {
			e.emitNode(en.key, false, true, true)
			e.writeIndicator(":", false, false, false)
		} else {
			e.writeIndicator("?", true, false, true)
			e.emitNode(en.key, false, true, false)
			e.writeIndent()
			e.writeIndicator(":", true, false, true)
		}
		e.emitNode(en.value, false, true, false)
	}
	e.indent = saved
}

// emitFlowMapping is emit_flow_mapping_key and its two value states.
func (e *emitter) emitFlowMapping(n *node) {
	e.writeIndicator("{", true, true, false)
	saved := e.increaseIndent(true, false)
	e.flowLevel++
	for i, en := range n.entries {
		if i > 0 {
			e.writeIndicator(",", false, false, false)
		}
		if e.column > bestWidth {
			e.writeIndent()
		}
		if en.key.kind == nodeScalar {
			e.analyzeEvent(en.key.scalar)
		}
		if en.key.kind == nodeScalar && e.checkSimpleKey() {
			e.emitNode(en.key, false, true, true)
			e.writeIndicator(":", false, false, false)
		} else {
			e.writeIndicator("?", true, false, false)
			e.emitNode(en.key, false, true, false)
			if e.column > bestWidth {
				e.writeIndent()
			}
			e.writeIndicator(":", true, false, false)
		}
		e.emitNode(en.value, false, true, false)
	}
	e.flowLevel--
	e.indent = saved
	e.writeIndicator("}", false, false, false)
}

func (e *emitter) checkSimpleKey() bool {
	if e.scalar.multiline {
		return false
	}
	length := len(e.tag.handle) + len(e.tag.suffix) + e.scalar.length
	return length <= 128
}

func (e *emitter) analyzeEvent(ev scalarEvent) {
	e.tag = tagData{}
	if ev.tag != "" && !ev.plain && !ev.quoted {
		e.analyzeTag(ev.tag)
	}
	e.analyzeScalar(ev.value)
}

// analyzeTag resolves a tag against the default directives "!" and "!!".
func (e *emitter) analyzeTag(tag string) {
	for _, d := range [...]struct{ handle, prefix string }{{"!", "!"}, {"!!", "tag:yaml.org,2002:"}} {
		if len(d.prefix) < len(tag) && strings.HasPrefix(tag, d.prefix) {
			e.tag = tagData{handle: d.handle, suffix: tag[len(d.prefix):]}
			return
		}
	}
	e.tag = tagData{suffix: tag}
}

func isBreakAt(s string, i int) bool {
	switch s[i] {
	case '\r', '\n':
		return true
	case 0xC2:
		return i+1 < len(s) && s[i+1] == 0x85
	case 0xE2:
		return i+2 < len(s) && s[i+1] == 0x80 && (s[i+2] == 0xA8 || s[i+2] == 0xA9)
	}
	return false
}

// isBlankzAt is IS_BLANKZ_AT: space, tab, break or end of string.
func isBlankzAt(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	return s[i] == ' ' || s[i] == '\t' || isBreakAt(s, i)
}

// isPrintableAt is IS_PRINTABLE_AT: tab, NEL and U+FEFF are not printable.
func isPrintableAt(s string, i int) bool {
	c := s[i]
	next := func() byte {
		if i+1 < len(s) {
			return s[i+1]
		}
		return 0
	}
	next2 := func() byte {
		if i+2 < len(s) {
			return s[i+2]
		}
		return 0
	}
	switch {
	case c == 0x0A, c >= 0x20 && c <= 0x7E:
		return true
	case c == 0xC2:
		return next() >= 0xA0
	case c > 0xC2 && c < 0xED:
		return true
	case c == 0xED:
		return next() < 0xA0
	case c == 0xEE:
		return true
	case c == 0xEF:
		if next() == 0xBB && next2() == 0xBF {
			return false // U+FEFF
		}
		if next() == 0xBF && (next2() == 0xBE || next2() == 0xBF) {
			return false // U+FFFE, U+FFFF
		}
		return true
	}
	return false
}

// widthAt is WIDTH_AT, clamped to the string so that malformed input cannot
// slice past its end.
func spaceAt(s string, i int) bool { return i < len(s) && s[i] == ' ' }

func widthAt(s string, i int) int {
	c := s[i]
	w := 0
	switch {
	case c&0x80 == 0:
		w = 1
	case c&0xE0 == 0xC0:
		w = 2
	case c&0xF0 == 0xE0:
		w = 3
	case c&0xF8 == 0xF0:
		w = 4
	}
	return min(w, len(s)-i)
}

func (e *emitter) analyzeScalar(s string) {
	d := &e.scalar
	*d = scalarData{length: len(s)}
	if s == "" {
		d.blockPlainAllowed = true
		d.singleQuotedAllowed = true
		return
	}
	var (
		blockIndicators, flowIndicators, lineBreaks, specialCharacters bool
		leadingSpace, leadingBreak, trailingSpace, trailingBreak       bool
		breakSpace, spaceBreak                                         bool
		previousSpace, previousBreak                                   bool
	)
	if strings.HasPrefix(s, "---") || strings.HasPrefix(s, "...") {
		blockIndicators, flowIndicators = true, true
	}
	precededByWhitespace := true
	followedByWhitespace := isBlankzAt(s, widthAt(s, 0))
	for i := 0; i < len(s); {
		c := s[i]
		w := widthAt(s, i)
		if w == 0 {
			w = 1 // invalid lead byte; callers reject invalid UTF-8 first
		}
		if i == 0 {
			switch c {
			case '#', ',', '[', ']', '{', '}', '&', '*', '!', '|', '>', '\'', '"', '%', '@', '`':
				flowIndicators, blockIndicators = true, true
			}
			if c == '?' || c == ':' {
				flowIndicators = true
				if followedByWhitespace {
					blockIndicators = true
				}
			}
			if c == '-' && followedByWhitespace {
				flowIndicators, blockIndicators = true, true
			}
		} else {
			switch c {
			case ',', '?', '[', ']', '{', '}':
				flowIndicators = true
			}
			if c == ':' {
				flowIndicators = true
				if followedByWhitespace {
					blockIndicators = true
				}
			}
			if c == '#' && precededByWhitespace {
				flowIndicators, blockIndicators = true, true
			}
		}
		// emitter->unicode is on, so only unprintable characters are special.
		if !isPrintableAt(s, i) {
			specialCharacters = true
		}
		brk := isBreakAt(s, i)
		if brk {
			lineBreaks = true
		}
		switch {
		case c == ' ':
			if i == 0 {
				leadingSpace = true
			}
			if i+w == len(s) {
				trailingSpace = true
			}
			if previousBreak {
				breakSpace = true
			}
			previousSpace, previousBreak = true, false
		case brk:
			if i == 0 {
				leadingBreak = true
			}
			if i+w == len(s) {
				trailingBreak = true
			}
			if previousSpace {
				spaceBreak = true
			}
			previousSpace, previousBreak = false, true
		default:
			previousSpace, previousBreak = false, false
		}
		precededByWhitespace = isBlankzAt(s, i)
		i += w
		if i < len(s) {
			followedByWhitespace = isBlankzAt(s, i+widthAt(s, i))
		}
	}
	d.multiline = lineBreaks
	d.flowPlainAllowed, d.blockPlainAllowed, d.singleQuotedAllowed, d.blockAllowed = true, true, true, true
	if leadingSpace || leadingBreak || trailingSpace || trailingBreak {
		d.flowPlainAllowed, d.blockPlainAllowed = false, false
	}
	if trailingSpace {
		d.blockAllowed = false
	}
	if breakSpace {
		d.flowPlainAllowed, d.blockPlainAllowed, d.singleQuotedAllowed = false, false, false
	}
	if spaceBreak || specialCharacters {
		d.flowPlainAllowed, d.blockPlainAllowed, d.singleQuotedAllowed, d.blockAllowed = false, false, false, false
	}
	if lineBreaks {
		d.flowPlainAllowed, d.blockPlainAllowed = false, false
	}
	if flowIndicators {
		d.flowPlainAllowed = false
	}
	if blockIndicators {
		d.blockPlainAllowed = false
	}
}

func (e *emitter) selectScalarStyle(ev scalarEvent) {
	style := ev.style
	noTag := e.tag.handle == "" && e.tag.suffix == ""
	if style == styleAny {
		style = stylePlain
	}
	if e.simpleKeyContext && e.scalar.multiline {
		style = styleDouble
	}
	if style == stylePlain {
		if (e.flowLevel > 0 && !e.scalar.flowPlainAllowed) || (e.flowLevel == 0 && !e.scalar.blockPlainAllowed) {
			style = styleSingle
		}
		if e.scalar.length == 0 && (e.flowLevel > 0 || e.simpleKeyContext) {
			style = styleSingle
		}
		if noTag && !ev.plain {
			style = styleSingle
		}
	}
	if style == styleSingle && !e.scalar.singleQuotedAllowed {
		style = styleDouble
	}
	if style == styleLiteral || style == styleFolded {
		if !e.scalar.blockAllowed || e.flowLevel > 0 || e.simpleKeyContext {
			style = styleDouble
		}
	}
	if noTag && !ev.quoted && style != stylePlain {
		e.tag.handle = "!"
	}
	e.scalar.style = style
}

func (e *emitter) processTag() {
	if e.tag.handle == "" && e.tag.suffix == "" {
		return
	}
	if e.tag.handle != "" {
		// write_tag_handle
		if !e.whitespace {
			e.put(' ')
		}
		e.out = append(e.out, e.tag.handle...)
		e.column += len(e.tag.handle)
		e.whitespace, e.indention = false, false
		if e.tag.suffix != "" {
			e.writeTagContent(e.tag.suffix)
		}
		return
	}
	e.writeIndicator("!<", true, false, false)
	e.writeTagContent(e.tag.suffix)
	e.writeIndicator(">", false, false, false)
}

func (e *emitter) writeTagContent(s string) {
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); {
		w := widthAt(s, i)
		if w == 0 {
			w = 1
		}
		c := s[i]
		if w == 1 && (c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-' ||
			strings.IndexByte(";/?:@&=+$,_.~*'()[]", c) >= 0) {
			e.put(c)
		} else {
			for _, b := range []byte(s[i : i+w]) {
				e.put('%')
				e.put(hex[b>>4])
				e.put(hex[b&0xF])
			}
		}
		i += w
	}
	e.whitespace, e.indention = false, false
}

func (e *emitter) processScalar(v string) {
	allowBreaks := !e.simpleKeyContext
	switch e.scalar.style {
	case stylePlain:
		e.writePlain(v, allowBreaks)
	case styleSingle:
		e.writeSingleQuoted(v, allowBreaks)
	case styleDouble:
		e.writeDoubleQuoted(v, allowBreaks)
	case styleLiteral:
		e.writeLiteral(v)
	case styleFolded:
		e.writeFolded(v)
	}
}

func (e *emitter) writePlain(s string, allowBreaks bool) {
	spaces, breaks := false, false
	if !e.whitespace && (len(s) > 0 || e.flowLevel > 0) {
		e.put(' ')
	}
	for i := 0; i < len(s); {
		w := max(widthAt(s, i), 1)
		switch {
		case s[i] == ' ':
			if allowBreaks && !spaces && e.column > bestWidth && !spaceAt(s, i+1) {
				e.writeIndent()
			} else {
				e.writeRune(s[i : i+w])
			}
			spaces = true
		case isBreakAt(s, i):
			if !breaks && s[i] == '\n' {
				e.putBreak()
			}
			e.writeBreak(s[i : i+w])
			e.indention = true
			breaks = true
		default:
			if breaks {
				e.writeIndent()
			}
			e.writeRune(s[i : i+w])
			e.indention = false
			spaces, breaks = false, false
		}
		i += w
	}
	e.whitespace, e.indention = false, false
}

func (e *emitter) writeSingleQuoted(s string, allowBreaks bool) {
	spaces, breaks := false, false
	e.writeIndicator("'", true, false, false)
	for i := 0; i < len(s); {
		w := max(widthAt(s, i), 1)
		switch {
		case s[i] == ' ':
			if allowBreaks && !spaces && e.column > bestWidth && i != 0 && i != len(s)-1 && !spaceAt(s, i+1) {
				e.writeIndent()
			} else {
				e.writeRune(s[i : i+w])
			}
			spaces = true
		case isBreakAt(s, i):
			if !breaks && s[i] == '\n' {
				e.putBreak()
			}
			e.writeBreak(s[i : i+w])
			e.indention = true
			breaks = true
		default:
			if breaks {
				e.writeIndent()
			}
			if s[i] == '\'' {
				e.put('\'')
			}
			e.writeRune(s[i : i+w])
			e.indention = false
			spaces, breaks = false, false
		}
		i += w
	}
	if breaks {
		e.writeIndent()
	}
	e.writeIndicator("'", false, false, false)
	e.whitespace, e.indention = false, false
}

// DoubleQuoted is s as a YAML output writes it between double quotes.
func DoubleQuoted(s string) string {
	e := newEmitter()
	e.writeDoubleQuoted(s, false)
	return string(e.out[1 : len(e.out)-1])
}

func (e *emitter) writeDoubleQuoted(s string, allowBreaks bool) {
	const hex = "0123456789ABCDEF"
	spaces := false
	e.writeIndicator("\"", true, false, false)
	for i := 0; i < len(s); {
		w := max(widthAt(s, i), 1)
		isBOM := strings.HasPrefix(s[i:], "\uFEFF")
		switch {
		case !isPrintableAt(s, i) || isBOM || isBreakAt(s, i) || s[i] == '"' || s[i] == '\\':
			r, _ := utf8.DecodeRuneInString(s[i:])
			v := int(r)
			e.put('\\')
			switch v {
			case 0x00:
				e.put('0')
			case 0x07:
				e.put('a')
			case 0x08:
				e.put('b')
			case 0x09:
				e.put('t')
			case 0x0A:
				e.put('n')
			case 0x0B:
				e.put('v')
			case 0x0C:
				e.put('f')
			case 0x0D:
				e.put('r')
			case 0x1B:
				e.put('e')
			case 0x22:
				e.put('"')
			case 0x5C:
				e.put('\\')
			case 0x85:
				e.put('N')
			case 0xA0:
				e.put('_')
			case 0x2028:
				e.put('L')
			case 0x2029:
				e.put('P')
			default:
				width := 8
				switch {
				case v <= 0xFF:
					e.put('x')
					width = 2
				case v <= 0xFFFF:
					e.put('u')
					width = 4
				default:
					e.put('U')
				}
				for k := (width - 1) * 4; k >= 0; k -= 4 {
					e.put(hex[(v>>k)&0xF])
				}
			}
			spaces = false
		case s[i] == ' ':
			if allowBreaks && !spaces && e.column > bestWidth && i != 0 && i != len(s)-1 {
				e.writeIndent()
				if i+1 < len(s) && s[i+1] == ' ' {
					e.put('\\')
				}
			} else {
				e.writeRune(s[i : i+w])
			}
			spaces = true
		default:
			e.writeRune(s[i : i+w])
			spaces = false
		}
		i += w
	}
	e.writeIndicator("\"", false, false, false)
	e.whitespace, e.indention = false, false
}

func (e *emitter) writeBlockScalarHints(s string) {
	if len(s) > 0 && (s[0] == ' ' || isBreakAt(s, 0)) {
		e.writeIndicator(string(rune('0'+bestIndent)), false, false, false)
	}
	e.openEnded = 0
	chomp := ""
	if len(s) == 0 {
		chomp = "-"
	} else {
		last := lastCharStart(s, len(s))
		switch {
		case !isBreakAt(s, last):
			chomp = "-"
		case last == 0, isBreakAt(s, lastCharStart(s, last)):
			chomp = "+"
			e.openEnded = 2
		}
	}
	if chomp != "" {
		e.writeIndicator(chomp, false, false, false)
	}
}

// lastCharStart returns the start of the character that ends just before end.
func lastCharStart(s string, end int) int {
	i := end - 1
	for i > 0 && s[i]&0xC0 == 0x80 {
		i--
	}
	return i
}

func (e *emitter) writeLiteral(s string) {
	breaks := true
	e.writeIndicator("|", true, false, false)
	e.writeBlockScalarHints(s)
	e.putBreak()
	e.indention, e.whitespace = true, true
	for i := 0; i < len(s); {
		w := max(widthAt(s, i), 1)
		if isBreakAt(s, i) {
			e.writeBreak(s[i : i+w])
			e.indention = true
			breaks = true
		} else {
			if breaks {
				e.writeIndent()
			}
			e.writeRune(s[i : i+w])
			e.indention = false
			breaks = false
		}
		i += w
	}
}

func (e *emitter) writeFolded(s string) {
	breaks, leadingSpaces := true, true
	e.writeIndicator(">", true, false, false)
	e.writeBlockScalarHints(s)
	e.putBreak()
	e.indention, e.whitespace = true, true
	for i := 0; i < len(s); {
		w := max(widthAt(s, i), 1)
		if isBreakAt(s, i) {
			if !breaks && !leadingSpaces && s[i] == '\n' {
				k := 0
				for i+k < len(s) && isBreakAt(s, i+k) {
					k += max(widthAt(s, i+k), 1)
				}
				if !isBlankzAt(s, i+k) {
					e.putBreak()
				}
			}
			e.writeBreak(s[i : i+w])
			e.indention = true
			breaks = true
		} else {
			if breaks {
				e.writeIndent()
				leadingSpaces = s[i] == ' ' || s[i] == '\t'
			}
			if !breaks && s[i] == ' ' && !spaceAt(s, i+1) && e.column > bestWidth {
				e.writeIndent()
			} else {
				e.writeRune(s[i : i+w])
			}
			e.indention = false
			breaks = false
		}
		i += w
	}
}
