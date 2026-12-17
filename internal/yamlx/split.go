// Upstream: lib/gitlab/config/loader/multi_doc_yaml.rb
// Upstream: lib/gitlab/ci/config/yaml/loader.rb
// Upstream: lib/gitlab/ci/config/yaml/result.rb

// Package yamlx turns the bytes of one configuration document into what
// GitLab's YAML loader produces (research/yaml-and-interpolation.md §A).
//
// This file holds the part that needs no parser: MultiDocYaml's regular
// expression split ([Split]), the mapping of libyaml marks back to the
// document ([Locator]), and the order in which GitLab checks, drops and picks
// the documents of a file ([Load], over a [ParseFunc] the constructor
// supplies). psycherr.go holds Psych's error text and the loader's rescue
// table.
package yamlx

import (
	"bytes"
	"errors"
	"sort"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// MaxDocuments is Ci::Config::Yaml::Loader::MAX_DOCUMENTS (loader.rb:9). The
// split makes at most MaxDocuments+1 pieces, so that a leading divider does
// not count towards the limit (multi_doc_yaml.rb:39-42,82-84).
const MaxDocuments = 2

// AllowedLeadingDirective is the one directive the CI loader allows before the
// first divider (loader.rb:53).
const AllowedLeadingDirective = "%YAML 1.1"

// gluedDivider is what join_leading_directives puts between a directive piece
// and the next one (multi_doc_yaml.rb:61).
const gluedDivider = "---\n"

var bom = []byte{0xEF, 0xBB, 0xBF}

// ErrInvalidUTF8 is returned by Split when the document is not valid UTF-8.
// GitLab's String#split raises ArgumentError ("invalid byte sequence in
// UTF-8") outside every rescue of the loader (research §A3), so there is no
// GitLab message to reproduce: callers report diag.YAMLInvalidUTF8.
var ErrInvalidUTF8 = errors.New("yamlx: document is not valid UTF-8")

// Segment maps a range of a piece's Text to the document.
type Segment struct {
	// Text is the offset in Piece.Text where the segment starts.
	Text int
	// Len is the segment's length in bytes of Text.
	Len int
	// Offset is the document offset of the segment's first byte. For the
	// synthetic divider of a glued piece it is the offset of the divider
	// GitLab replaced.
	Offset int
	// Synthetic marks the "---\n" join_leading_directives inserts: its bytes
	// are not in the document.
	Synthetic bool
}

// Piece is one string MultiDocYaml hands to Loader::Yaml.new: a field of
// `config.split(/^---\s+/, 3)`, or a leading directive field glued to the
// next one.
type Piece struct {
	// Index is the piece's 0-based position in the split.
	Index int
	// Text is the exact string GitLab parses, byte order mark included (the
	// loader strips it, see Body). It aliases the document's bytes unless the
	// piece is glued; it must not be modified.
	Text []byte
	// Offset is the document offset of Text's first byte, and End the offset
	// just past its last one (for a glued piece, past the second field).
	Offset, End int
	// Line and Column are the 1-based position of Offset in the document, as
	// Locator.Pos counts it. A piece starts mid-line when the divider's `\s+`
	// consumed the next line's indentation.
	Line, Column int
	// Glued reports that join_leading_directives made the piece from a
	// directive-only field, "---\n" and the next field.
	Glued bool
	// Segments map Text to the document, in order; they cover Text exactly.
	Segments []Segment

	bodyLines []int // offsets in Body() where each libyaml line starts
}

// Source returns the piece as source.Document records it.
func (p *Piece) Source() source.Piece { return source.Piece{Offset: p.Offset, Line: p.Line} }

// BOM reports whether Text starts with a UTF-8 byte order mark, which
// Loader::Yaml strips before parsing (yaml.rb:23-28).
func (p *Piece) BOM() bool { return bytes.HasPrefix(p.Text, bom) }

// Body is the text safe_load parses: Text without a leading byte order mark.
// libyaml marks are relative to Body.
func (p *Piece) Body() []byte { return bytes.TrimPrefix(p.Text, bom) }

// TextOffset maps an offset in Text to the document. Inside the synthetic
// divider of a glued piece it returns the offset of the real divider and
// false. An offset at or past the end of Text maps to End.
func (p *Piece) TextOffset(i int) (int, bool) {
	if i < 0 {
		i = 0
	}
	for _, s := range p.Segments {
		if i < s.Text+s.Len {
			if s.Synthetic {
				return s.Offset, false
			}
			return s.Offset + i - s.Text, true
		}
	}
	return p.End, true
}

// BodyOffset maps a byte offset in Body (libyaml's Mark.Offset) to the
// document, as TextOffset does.
func (p *Piece) BodyOffset(i int) (int, bool) {
	return p.TextOffset(i + len(p.Text) - len(p.Body()))
}

// MarkOffset maps a libyaml mark (0-based line and column, in characters,
// relative to Body) to a document offset, with TextOffset's second result. A
// mark past the end of its line or of Body is clamped to that end.
func (p *Piece) MarkOffset(m Mark) (int, bool) {
	body := p.Body()
	lines := p.bodyLines
	if m.Line < 0 || len(lines) == 0 {
		return p.TextOffset(len(p.Text) - len(body))
	}
	if m.Line >= len(lines) {
		return p.TextOffset(len(p.Text))
	}
	i := lines[m.Line]
	for c := 0; c < m.Column && i < len(body); c++ {
		if n := breakLen(body[i:]); n > 0 {
			break
		}
		_, w := utf8.DecodeRune(body[i:])
		i += w
	}
	return p.TextOffset(i + len(p.Text) - len(body))
}

// Split reproduces MultiDocYaml#documents up to the parse: it splits data as
// `data.split(/^---\s+/, MaxDocuments + 1)` does in Ruby, then glues a
// leading directive-only piece to the next (join_leading_directives). Every
// piece Ruby returns is kept, blank ones included: GitLab drops blank
// documents only after parsing them (see Load).
//
// maxYAMLSizeBytes is the max_yaml_size_bytes setting: a leading piece larger
// than it is never glued (multi_doc_yaml.rb:67). Split returns
// ErrInvalidUTF8 when data is not valid UTF-8, and no pieces for empty data
// (Ruby's "".split returns []).
//
// The divider is `---` at the start of a line (after "\n" only, not "\r"),
// followed by one or more of " \t\n\v\f\r", all of which it consumes,
// including the next lines' indentation. A divider inside a block or quoted
// scalar splits like any other.
func Split(data []byte, maxYAMLSizeBytes int64) ([]Piece, error) {
	if !utf8.Valid(data) {
		return nil, ErrInvalidUTF8
	}
	if len(data) == 0 {
		return nil, nil
	}
	type field struct{ start, end, divEnd int } // divEnd: end of the divider after the field, or -1
	var fields []field
	start := 0
	for len(fields) < MaxDocuments {
		ds, de, ok := nextDivider(data, start)
		if !ok {
			break
		}
		fields = append(fields, field{start, ds, de})
		start = de
	}
	fields = append(fields, field{start, len(data), -1})

	loc := NewLocator(0, data)
	mk := func(i, s, e int) Piece {
		p := Piece{Index: i, Text: data[s:e:e], Offset: s, End: e, Segments: []Segment{{Text: 0, Len: e - s, Offset: s}}}
		p.Line, p.Column = loc.lineCol(s)
		p.bodyLines = lineStarts(p.Body())
		return p
	}
	if len(fields) > 1 && directivesOnly(data[fields[0].start:fields[0].end], maxYAMLSizeBytes) {
		f0, f1 := fields[0], fields[1]
		text := make([]byte, 0, f0.end-f0.start+len(gluedDivider)+f1.end-f1.start)
		text = append(text, data[f0.start:f0.end]...)
		text = append(text, gluedDivider...)
		text = append(text, data[f1.start:f1.end]...)
		n0 := f0.end - f0.start
		p := Piece{
			Text: text, Offset: f0.start, End: f1.end, Glued: true,
			Segments: []Segment{
				{Text: 0, Len: n0, Offset: f0.start},
				{Text: n0, Len: len(gluedDivider), Offset: f0.end, Synthetic: true},
				{Text: n0 + len(gluedDivider), Len: f1.end - f1.start, Offset: f1.start},
			},
		}
		p.Line, p.Column = loc.lineCol(p.Offset)
		p.bodyLines = lineStarts(p.Body())
		pieces := []Piece{p}
		for _, f := range fields[2:] {
			pieces = append(pieces, mk(len(pieces), f.start, f.end))
		}
		return pieces, nil
	}
	pieces := make([]Piece, 0, len(fields))
	for i, f := range fields {
		pieces = append(pieces, mk(i, f.start, f.end))
	}
	return pieces, nil
}

// nextDivider finds the first match of /^---\s+/ at or after from: its start
// and end.
func nextDivider(data []byte, from int) (start, end int, ok bool) {
	for i := from; i+3 < len(data); i++ {
		if i > 0 && data[i-1] != '\n' {
			j := bytes.IndexByte(data[i:], '\n')
			if j < 0 {
				return 0, 0, false
			}
			i += j // the loop's i++ moves past the newline
			continue
		}
		if data[i] != '-' || data[i+1] != '-' || data[i+2] != '-' || !rubySpace(data[i+3]) {
			continue
		}
		e := i + 4
		for e < len(data) && rubySpace(data[e]) {
			e++
		}
		return i, e, true
	}
	return 0, 0, false
}

// rubySpace is Onigmo's \s for a UTF-8 string: [ \t\n\v\f\r].
func rubySpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

// directivesOnly is allowed_directives_only? (multi_doc_yaml.rb:64-80) with
// the CI loader's single allowed directive.
func directivesOnly(raw []byte, maxYAMLSizeBytes int64) bool {
	if int64(len(raw)) > maxYAMLSizeBytes {
		return false
	}
	raw = bytes.TrimPrefix(raw, bom)
	found := false
	for len(raw) > 0 {
		line := raw
		if i := bytes.IndexByte(raw, '\n'); i >= 0 {
			line, raw = raw[:i+1], raw[i+1:]
		} else {
			raw = nil
		}
		line = rubyStrip(line)
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		if string(line) != AllowedLeadingDirective {
			return false
		}
		found = true
	}
	return found
}

// rubyStrip is String#strip: it removes "\0\t\n\v\f\r " from both ends.
func rubyStrip(b []byte) []byte {
	return bytes.Trim(b, "\x00\t\n\v\f\r ")
}

// breakLen returns the length of the libyaml line break at the start of b
// (CRLF, CR, LF, NEL, LS or PS), or 0.
func breakLen(b []byte) int {
	switch {
	case len(b) == 0:
		return 0
	case b[0] == '\r':
		if len(b) > 1 && b[1] == '\n' {
			return 2
		}
		return 1
	case b[0] == '\n':
		return 1
	case len(b) > 1 && b[0] == 0xC2 && b[1] == 0x85:
		return 2
	case len(b) > 2 && b[0] == 0xE2 && b[1] == 0x80 && (b[2] == 0xA8 || b[2] == 0xA9):
		return 3
	}
	return 0
}

// lineStarts returns the offsets where each line of b starts, counting line
// breaks as libyaml does (SKIP_LINE: CRLF is one break).
func lineStarts(b []byte) []int {
	starts := []int{0}
	for i := 0; i < len(b); {
		if n := breakLen(b[i:]); n > 0 {
			i += n
			starts = append(starts, i)
			continue
		}
		i++
	}
	return starts
}

// Locator turns document offsets into positions. Lines break where libyaml
// breaks them and columns count code points, as prov.Pos requires; a byte
// order mark at the start of the document takes no column.
type Locator struct {
	doc   prov.DocID
	data  []byte
	lines []int
}

// NewLocator returns a Locator for document id with bytes data.
func NewLocator(id prov.DocID, data []byte) *Locator {
	return &Locator{doc: id, data: data, lines: lineStarts(data)}
}

// Pos returns the position of document offset off (clamped to the document).
func (l *Locator) Pos(off int) prov.Pos {
	off = max(0, min(off, len(l.data)))
	line, col := l.lineCol(off)
	return prov.Pos{Doc: l.doc, Line: int32(line), Col: int32(col), Offset: int32(off)}
}

// MarkPos returns the document position of libyaml mark m of piece p.
func (l *Locator) MarkPos(p *Piece, m Mark) prov.Pos {
	off, _ := p.MarkOffset(m)
	return l.Pos(off)
}

func (l *Locator) lineCol(off int) (line, col int) {
	n := sort.Search(len(l.lines), func(i int) bool { return l.lines[i] > off }) - 1
	start := l.lines[n]
	if start == 0 && bytes.HasPrefix(l.data, bom) && off >= len(bom) {
		start = len(bom)
	}
	if off < start {
		off = start
	}
	return n + 1, utf8.RuneCount(l.data[start:off]) + 1
}

// Doc is what the constructor reports for one parsed piece: the facts
// MultiDocYaml and Yaml::Result read from Loader::Yaml.
type Doc interface {
	// Blank is ActiveSupport's blank? of the parsed value: true for nil,
	// false, an empty or white-space-only string, an empty hash or array.
	Blank() bool
	// Check is Loader::Yaml#load_raw!: nil, or a *FormatError for "The
	// parsed YAML is too big" (checked first) or "Invalid configuration
	// format" (the value is not a hash).
	Check() error
	// HasSpec reports whether the value, a hash, has the key :spec once
	// deep_symbolize_keys has run (a "spec" or :spec key). Called only after
	// Check returned nil.
	HasSpec() bool
}

// ParseFunc parses one piece as Loader::Yaml.new does after its size check:
// it parses p.Body() with safe_load semantics, building only the stream's
// first document (Psych.parse returns at the first end_document, so later
// documents of the last piece are never seen, errors included). It returns
// the raw failure, a *SyntaxError, *Exception or *ArgumentError, which Load
// passes through Rescue; any other error is returned to Load's caller
// unchanged, as an exception GitLab does not rescue.
type ParseFunc[D Doc] func(p *Piece) (D, error)

// Loaded is a file as Ci::Config::Yaml::Loader#load_uninterpolated_yaml
// leaves it.
type Loaded[D Doc] struct {
	// Pieces is the split, including pieces whose documents were dropped.
	Pieces []Piece
	// Docs are the documents GitLab keeps, blank ones dropped, in order, and
	// DocPieces the index in Pieces of each.
	Docs      []D
	DocPieces []int
	// Header is the index in Docs of the spec: header, or -1.
	Header int
	// Content is the index in Docs of the content, or -1 when there is no
	// document and the content is the empty hash.
	Content int
}

// HasHeader is Yaml::Result#has_header?.
func (l *Loaded[D]) HasHeader() bool { return l.Header >= 0 }

// Load runs the loader's checks in GitLab's order (multi_doc_yaml.rb:43-53,
// yaml.rb:18-62, result.rb:25-41):
//
//  1. Split.
//  2. For each piece in turn: the raw size check ("The provided YAML is too
//     big", on Text, byte order mark and glued divider included), then parse;
//     the first failure ends the load. Every piece is parsed, even one whose
//     document will be dropped or ignored.
//  3. Blank documents are dropped (the leading one, then all, reject_empty).
//  4. For each kept document in turn: Check.
//  5. A file has a header when it keeps at least two documents and the first
//     has a spec key; its content is then the last document, otherwise the
//     first, or {} when there is none.
//
// Errors are a *FormatError carrying GitLab's message, ErrInvalidUTF8, or an
// unrescued error from parse.
func Load[D Doc](data []byte, maxYAMLSizeBytes int64, parse ParseFunc[D]) (*Loaded[D], error) {
	pieces, err := Split(data, maxYAMLSizeBytes)
	if err != nil {
		return nil, err
	}
	res := &Loaded[D]{Pieces: pieces, Header: -1, Content: -1}
	all := make([]D, len(pieces))
	for i := range pieces {
		p := &pieces[i]
		if int64(len(p.Text)) > maxYAMLSizeBytes {
			return nil, NewFormatError(diag.YAMLRawSize, nil)
		}
		d, err := parse(p)
		if err != nil {
			return nil, Rescue(err, p.Text)
		}
		all[i] = d
	}
	for i, d := range all {
		if !d.Blank() {
			res.Docs = append(res.Docs, d)
			res.DocPieces = append(res.DocPieces, i)
		}
	}
	for _, d := range res.Docs {
		if err := d.Check(); err != nil {
			return nil, err
		}
	}
	switch n := len(res.Docs); {
	case n > 1 && res.Docs[0].HasSpec():
		res.Header, res.Content = 0, n-1
	case n > 0:
		res.Content = 0
	}
	return res, nil
}

// HeaderUnsupported is the TOOL diagnostic for a file with a spec: header:
// inputs and interpolation are not implemented yet (feature header.spec), so
// the result is incomplete. span is the header's position, nil when unknown.
func HeaderUnsupported(path prov.Path, span *prov.Span) diag.Diagnostic {
	return diag.Unsupported("header.spec", prov.StageLoaded, path, span)
}
