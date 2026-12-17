// Package libyaml is a pure-Go port of libyaml 0.2.5's reader, scanner and
// parser, vendored from go.yaml.in/yaml/v3 (see VENDORED.md), with a small
// exported event API on top.
//
// It produces the same event stream as libyaml, which is what Ruby's Psych
// (and so GitLab) builds its documents from, plus a byte offset on every
// mark. It does not resolve scalars, build nodes, apply merge keys or split
// documents the way GitLab does: those belong to the layers above it.
//
// Marks follow libyaml exactly:
//
//   - Line is 0-based and counts line breaks (LF, CR, CRLF as one break,
//     and the Unicode breaks NEL, LS and PS).
//   - Column is 0-based and counts characters (Unicode code points), not
//     bytes. A tab is one character. A byte-order mark at the start of a
//     line counts as one column, as in libyaml (and so in Psych).
//   - Index is 0-based and counts characters from the start of the stream;
//     a CRLF break counts as two.
//   - Offset is the 0-based byte offset into the input. It is not part of
//     libyaml; it is what provenance spans are built from.
//
// Psych prints Line+1 and Column+1.
package libyaml

import (
	"errors"
	"fmt"
	"io"
)

// Mark is a position in the input. See the package documentation for what
// each field counts.
type Mark struct {
	Line   int // 0-based line.
	Column int // 0-based column, in characters.
	Index  int // 0-based character index (libyaml's mark.index).
	Offset int // 0-based byte offset into the input.
}

func (m Mark) String() string {
	return fmt.Sprintf("line %d column %d (offset %d)", m.Line+1, m.Column+1, m.Offset)
}

func markOf(m yaml_mark_t) Mark {
	return Mark{Line: m.line, Column: m.column, Index: m.index, Offset: m.offset}
}

// Encoding is the stream encoding, as libyaml reports it.
type Encoding int

// Encodings. The values are libyaml's, and so Psych's
// (Psych::Parser::ANY, UTF8, UTF16LE, UTF16BE).
const (
	AnyEncoding Encoding = iota
	UTF8
	UTF16LE
	UTF16BE
)

// EventType is the kind of an Event.
type EventType int

// Event types, in libyaml's order.
const (
	NoEvent EventType = iota
	StreamStart
	StreamEnd
	DocumentStart
	DocumentEnd
	Alias
	Scalar
	SequenceStart
	SequenceEnd
	MappingStart
	MappingEnd
)

var eventTypeNames = [...]string{
	NoEvent:       "none",
	StreamStart:   "stream start",
	StreamEnd:     "stream end",
	DocumentStart: "document start",
	DocumentEnd:   "document end",
	Alias:         "alias",
	Scalar:        "scalar",
	SequenceStart: "sequence start",
	SequenceEnd:   "sequence end",
	MappingStart:  "mapping start",
	MappingEnd:    "mapping end",
}

func (t EventType) String() string {
	if t >= 0 && int(t) < len(eventTypeNames) {
		return eventTypeNames[t]
	}
	return fmt.Sprintf("EventType(%d)", int(t))
}

// ScalarStyle is the style a scalar was written in. The values are
// libyaml's, and so Psych's (Psych::Nodes::Scalar::PLAIN = 1, ...).
type ScalarStyle int

// Scalar styles.
const (
	AnyScalarStyle ScalarStyle = iota
	PlainStyle
	SingleQuotedStyle
	DoubleQuotedStyle
	LiteralStyle
	FoldedStyle
)

// CollectionStyle is the style a sequence or mapping was written in. The
// values are libyaml's (BLOCK = 1, FLOW = 2), and so Psych's.
type CollectionStyle int

// Collection styles.
const (
	AnyCollectionStyle CollectionStyle = iota
	BlockStyle
	FlowStyle
)

// VersionDirective is a %YAML directive.
type VersionDirective struct {
	Major, Minor int
}

// TagDirective is a %TAG directive.
type TagDirective struct {
	Handle, Prefix string
}

// Event is one libyaml parser event. Fields that do not apply to the event's
// Type are zero.
type Event struct {
	Type EventType

	// Start and End are libyaml's event marks.
	Start, End Mark

	// Encoding is set on StreamStart.
	Encoding Encoding

	// Version and TagDirectives are the directives of a DocumentStart, as
	// written in the document (nil when absent). libyaml's default tag
	// handles ("!" and "!!") are not listed.
	Version       *VersionDirective
	TagDirectives []TagDirective

	// Implicit is libyaml's implicit flag: on DocumentStart and DocumentEnd,
	// true when there is no "---" or "..." marker; on SequenceStart and
	// MappingStart, true when there is no tag; on Scalar it is libyaml's
	// plain_implicit (true for an untagged plain scalar).
	Implicit bool

	// QuotedImplicit is libyaml's quoted_implicit, on Scalar only (true for
	// an untagged non-plain scalar).
	QuotedImplicit bool

	// Anchor is the anchor name of a Scalar, SequenceStart or MappingStart,
	// or the name an Alias refers to. Empty when absent.
	Anchor string

	// Tag is the resolved tag of a Scalar, SequenceStart or MappingStart
	// (handles expanded: "!!str" is "tag:yaml.org,2002:str"). Empty when the
	// node is untagged. A lone "!" is reported as "!".
	Tag string

	// Value is the value of a Scalar.
	Value string

	// ScalarStyle is set on Scalar.
	ScalarStyle ScalarStyle

	// CollectionStyle is set on SequenceStart and MappingStart.
	CollectionStyle CollectionStyle
}

// ErrorKind says which stage of libyaml found an error.
type ErrorKind int

// Error kinds, in libyaml's order (yaml_error_type_t). Internal is ours: a
// panic inside the vendored code, which is a bug in this package.
const (
	NoError ErrorKind = iota
	MemoryError
	ReaderError
	ScannerError
	ParserError
	Internal ErrorKind = 100
)

func (k ErrorKind) String() string {
	switch k {
	case NoError:
		return "no error"
	case MemoryError:
		return "memory error"
	case ReaderError:
		return "reader error"
	case ScannerError:
		return "scanner error"
	case ParserError:
		return "parser error"
	case Internal:
		return "internal error"
	}
	return fmt.Sprintf("ErrorKind(%d)", int(k))
}

// Error is a libyaml error, with exactly the fields libyaml's parser
// exposes.
//
// Psych builds Psych::SyntaxError from it (ext/psych/psych_parser.c,
// make_exception) as:
//
//	line    = ContextMark.Line + 1
//	column  = ContextMark.Column + 1
//	offset  = ProblemOffset
//	message = "(<file>): " + [Problem, Context].compact.join(" ") +
//	          " at line <line> column <column>"
//
// so Psych reports the context mark, not the problem mark, and reports
// line 1 column 1 when libyaml set no context mark (most parser errors
// without a context, and every reader error). HasContextMark tells the two
// cases apart; ContextMark is the zero Mark when it is false.
type Error struct {
	Kind ErrorKind

	// Problem is libyaml's problem text ("did not find expected key").
	Problem string
	// ProblemMark is where the problem was found. Unset (zero) for reader
	// errors, as in libyaml.
	ProblemMark Mark
	// ProblemOffset and ProblemValue are set by reader errors only: the
	// byte offset of the bad input and the offending octet or code point
	// (-1 when there is none).
	ProblemOffset int
	ProblemValue  int

	// Context is libyaml's context text ("while parsing a block mapping"),
	// or "" when libyaml set none.
	Context string
	// ContextMark is the mark Psych reports.
	ContextMark    Mark
	HasContextMark bool
}

// Error formats the error as Psych's SyntaxError message does, with
// "<unknown>" as the file name.
func (e *Error) Error() string {
	return e.PsychMessage("")
}

// PsychMessage formats the error exactly as Psych::SyntaxError#message does
// for a parse of the given file name ("" means no file name, which Psych
// prints as "<unknown>").
func (e *Error) PsychMessage(file string) string {
	if file == "" {
		file = "<unknown>"
	}
	return fmt.Sprintf("(%s): %s at line %d column %d", file, e.PsychProblemAndContext(), e.PsychLine(), e.PsychColumn())
}

// PsychProblemAndContext is the problem and the context joined with a
// space, leaving out an empty one, as Psych does.
func (e *Error) PsychProblemAndContext() string {
	switch {
	case e.Problem == "":
		return e.Context
	case e.Context == "":
		return e.Problem
	}
	return e.Problem + " " + e.Context
}

// PsychLine is Psych::SyntaxError#line: the context mark's 1-based line.
func (e *Error) PsychLine() int { return e.ContextMark.Line + 1 }

// PsychColumn is Psych::SyntaxError#column: the context mark's 1-based
// column, in characters.
func (e *Error) PsychColumn() int { return e.ContextMark.Column + 1 }

// Parser yields the libyaml events of one YAML stream.
type Parser struct {
	p    yaml_parser_t
	err  error
	done bool
}

// NewParser returns a parser over UTF-8 input, configured as Psych
// configures libyaml for a UTF-8 Ruby string: the encoding is set
// explicitly, so a leading byte-order mark is skipped by the scanner and
// counts as one column.
func NewParser(input []byte) *Parser {
	return NewParserEncoding(input, UTF8)
}

// NewParserEncoding returns a parser with the given input encoding.
// AnyEncoding makes libyaml detect it from a byte-order mark (UTF-8 when
// there is none), as Psych does for a binary (ASCII-8BIT) Ruby string; a
// detected BOM is then consumed by the reader and does not count as a
// column, but it does count in Offset.
func NewParserEncoding(input []byte, enc Encoding) *Parser {
	p := &Parser{}
	yaml_parser_initialize(&p.p)
	yaml_parser_set_input_string(&p.p, input)
	if enc != AnyEncoding {
		yaml_parser_set_encoding(&p.p, yaml_encoding_t(enc))
	}
	return p
}

// Next returns the next event. After the StreamEnd event it returns io.EOF.
// On a syntax error it returns an *Error, and returns the same error on
// every later call.
func (p *Parser) Next() (ev Event, err error) {
	if p.err != nil {
		return Event{}, p.err
	}
	if p.done {
		return Event{}, io.EOF
	}
	defer func() {
		if r := recover(); r != nil {
			// The vendored code panics on a few states it considers
			// impossible. Report them instead of crashing the caller.
			p.err = &Error{Kind: Internal, Problem: fmt.Sprint(r), ProblemValue: -1}
			ev, err = Event{}, p.err
		}
	}()
	var e yaml_event_t
	if !yaml_parser_parse(&p.p, &e) || p.p.error != yaml_NO_ERROR {
		p.err = p.error()
		return Event{}, p.err
	}
	if e.typ == yaml_NO_EVENT {
		// libyaml returns no event after the end of the stream.
		p.done = true
		return Event{}, io.EOF
	}
	ev = convertEvent(&e)
	if ev.Type == StreamEnd {
		p.done = true
	}
	return ev, nil
}

// Parse returns every event of the input, stopping at the first error. The
// events before the error are returned with it.
func Parse(input []byte) ([]Event, error) {
	p := NewParser(input)
	var events []Event
	for {
		ev, err := p.Next()
		if errors.Is(err, io.EOF) {
			return events, nil
		}
		if err != nil {
			return events, err
		}
		events = append(events, ev)
	}
}

func (p *Parser) error() *Error {
	y := &p.p
	e := &Error{
		Kind:          ErrorKind(y.error),
		Problem:       y.problem,
		Context:       y.context,
		ProblemOffset: y.problem_offset,
		ProblemValue:  y.problem_value,
	}
	if e.Kind == NoError {
		// The parser failed without saying why; never report success.
		e.Kind = Internal
		e.Problem = "libyaml failed without an error"
	}
	if y.error == yaml_SCANNER_ERROR || y.error == yaml_PARSER_ERROR {
		e.ProblemMark = markOf(y.problem_mark)
	}
	// libyaml sets a context mark on every scanner error and on parser
	// errors raised with a context; the others leave it zeroed.
	if y.error == yaml_SCANNER_ERROR || y.context != "" {
		e.ContextMark = markOf(y.context_mark)
		e.HasContextMark = true
	}
	return e
}

func convertEvent(e *yaml_event_t) Event {
	ev := Event{
		Type:           EventType(e.typ),
		Start:          markOf(e.start_mark),
		End:            markOf(e.end_mark),
		Anchor:         string(e.anchor),
		Tag:            string(e.tag),
		Implicit:       e.implicit,
		QuotedImplicit: e.quoted_implicit,
	}
	switch ev.Type {
	case StreamStart:
		ev.Encoding = Encoding(e.encoding)
	case DocumentStart:
		if v := e.version_directive; v != nil {
			ev.Version = &VersionDirective{Major: v.major, Minor: v.minor}
		}
		for _, td := range e.tag_directives {
			ev.TagDirectives = append(ev.TagDirectives, TagDirective{Handle: string(td.handle), Prefix: string(td.prefix)})
		}
	case Scalar:
		ev.Value = string(e.value)
		ev.ScalarStyle = scalarStyle(e.scalar_style())
	case SequenceStart:
		ev.CollectionStyle = CollectionStyle(e.sequence_style())
	case MappingStart:
		ev.CollectionStyle = CollectionStyle(e.mapping_style())
	}
	return ev
}

// scalarStyle maps the port's bit-flag scalar styles to libyaml's values.
func scalarStyle(s yaml_scalar_style_t) ScalarStyle {
	switch s {
	case yaml_PLAIN_SCALAR_STYLE:
		return PlainStyle
	case yaml_SINGLE_QUOTED_SCALAR_STYLE:
		return SingleQuotedStyle
	case yaml_DOUBLE_QUOTED_SCALAR_STYLE:
		return DoubleQuotedStyle
	case yaml_LITERAL_SCALAR_STYLE:
		return LiteralStyle
	case yaml_FOLDED_SCALAR_STYLE:
		return FoldedStyle
	}
	return AnyScalarStyle
}
