package prov

import (
	"fmt"
	"unicode/utf8"
)

// DocID identifies one fetched configuration document within a run. IDs are
// dense, start at 0 and are assigned in include-resolution order, so the root
// document is usually 0. The mapping from DocID to the document itself (its
// location, kind, bytes) lives outside this package (source.Document,
// include.Graph); prov only carries the number.
type DocID uint32

// String returns the ID as "doc<N>", for example "doc0". Human output should
// replace it with the document's display path.
func (d DocID) String() string { return fmt.Sprintf("doc%d", uint32(d)) }

// Pos is the position of a character in a source document.
//
// Line and Col are 1-based. Col counts Unicode code points from the start of
// the line, as libyaml and Psych do (a tab counts as one column, a multi-byte
// character as one column). Offset is the 0-based byte offset of the
// character in the document's bytes. The zero Pos is not a valid position and
// is used to mean "no position".
type Pos struct {
	Doc    DocID
	Line   int32
	Col    int32
	Offset int32
}

// IsValid reports whether p denotes a real position: Line and Col at least 1
// and Offset not negative. It cannot check that p lies inside its document.
func (p Pos) IsValid() bool { return p.Line >= 1 && p.Col >= 1 && p.Offset >= 0 }

// String returns "doc<N>:<line>:<col>", or "-" for an invalid position.
func (p Pos) String() string {
	if !p.IsValid() {
		return "-"
	}
	return fmt.Sprintf("%s:%d:%d", p.Doc, p.Line, p.Col)
}

// Compare orders positions by document, then by offset (then line and column,
// for positions built without consistent offsets). It returns -1, 0 or +1.
func (p Pos) Compare(q Pos) int {
	switch {
	case p.Doc != q.Doc:
		return cmpInt(int64(p.Doc), int64(q.Doc))
	case p.Offset != q.Offset:
		return cmpInt(int64(p.Offset), int64(q.Offset))
	case p.Line != q.Line:
		return cmpInt(int64(p.Line), int64(q.Line))
	default:
		return cmpInt(int64(p.Col), int64(q.Col))
	}
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// Span is a half-open range of source text: Start is the first character,
// End is the position just after the last one. Spans are kept for scalars so
// that diagnostics can underline exact text; for collections and keys the
// span covers the token(s) the parser reports. The zero Span is invalid and
// means "no span".
type Span struct {
	Start, End Pos
}

// SpanOf returns the span from start to end.
func SpanOf(start, end Pos) Span { return Span{Start: start, End: end} }

// PointSpan returns the empty span at p (Start == End), for sites that have a
// position but no extent.
func PointSpan(p Pos) Span { return Span{Start: p, End: p} }

// IsValid reports whether both ends are valid positions in the same document
// and End does not precede Start.
func (s Span) IsValid() bool {
	return s.Start.IsValid() && s.End.IsValid() && s.Start.Doc == s.End.Doc &&
		s.Start.Compare(s.End) <= 0
}

// IsEmpty reports whether the span covers no bytes.
func (s Span) IsEmpty() bool { return s.Start.Offset == s.End.Offset }

// Len returns the length of the span in bytes.
func (s Span) Len() int { return int(s.End.Offset - s.Start.Offset) }

// Doc returns the document the span lies in.
func (s Span) Doc() DocID { return s.Start.Doc }

// Contains reports whether p lies within s: same document and
// Start.Offset <= p.Offset < End.Offset. An empty span contains only its own
// start position.
func (s Span) Contains(p Pos) bool {
	if p.Doc != s.Start.Doc {
		return false
	}
	if s.IsEmpty() {
		return p.Offset == s.Start.Offset
	}
	return p.Offset >= s.Start.Offset && p.Offset < s.End.Offset
}

// String returns "doc<N>:<line>:<col>-<line>:<col>", "doc<N>:<line>:<col>"
// for an empty span, or "-" for an invalid one.
func (s Span) String() string {
	if !s.IsValid() {
		return "-"
	}
	if s.Start == s.End {
		return s.Start.String()
	}
	return fmt.Sprintf("%s-%d:%d", s.Start, s.End.Line, s.End.Col)
}

// PosOf returns the position of the byte at offset in src, a document whose
// ID is doc. offset may equal len(src) (the end-of-document position); it is
// clamped to [0, len(src)].
//
// Line breaks are those of YAML 1.1 as libyaml recognises them: LF, CR, CRLF
// (one break), NEL (U+0085), LS (U+2028) and PS (U+2029). Columns count code
// points; an invalid UTF-8 byte counts as one column; a byte-order mark at
// offset 0 counts as zero columns, because libyaml strips it before scanning.
// An offset inside a multi-byte character gets the column of that character.
//
// PosOf scans from the start of src; callers needing many positions should
// track them while scanning instead.
func PosOf(doc DocID, src []byte, offset int) Pos {
	offset = max(0, min(offset, len(src)))
	line, col := int32(1), int32(1)
	i := 0
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		i = 3
		if offset < 3 {
			return Pos{Doc: doc, Line: 1, Col: 1, Offset: int32(offset)}
		}
	}
	for i < offset {
		r, size := utf8.DecodeRune(src[i:])
		if i+size > offset {
			break // offset points inside this character
		}
		switch {
		case r == '\r' && i+1 < len(src) && src[i+1] == '\n':
			if i+1 >= offset {
				// offset is on the LF of a CRLF: same line, next column.
				col++
				i += size
				continue
			}
			size = 2
			line, col = line+1, 1
		case r == '\n' || r == '\r' || r == 0x85 || r == 0x2028 || r == 0x2029:
			line, col = line+1, 1
		default:
			col++
		}
		i += size
	}
	return Pos{Doc: doc, Line: line, Col: col, Offset: int32(offset)}
}
