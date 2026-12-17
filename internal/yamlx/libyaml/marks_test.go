package libyaml

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf8"
)

// The expected marks below were checked against Psych 5.2.2 / libyaml 0.2.5
// (Handler#event_location gives line and column; testdata/psych/mark-*.json
// records the same inputs) and against C libyaml 0.2.5 for the character
// index (testdata/libyaml-events.c). Offsets are byte offsets counted by
// hand in the input literals.
func TestMarks(t *testing.T) {
	type span struct {
		typ        EventType
		value      string
		start, end Mark
	}
	tests := []struct {
		name  string
		input string
		want  []span // the scalar events, in order
	}{
		{
			name:  "multi-byte: columns count code points, offsets count bytes",
			input: "été: café\n日本: [語, 😀x]\n",
			want: []span{
				{Scalar, "été", Mark{0, 0, 0, 0}, Mark{0, 3, 3, 5}},
				{Scalar, "café", Mark{0, 5, 5, 7}, Mark{0, 9, 9, 12}},
				{Scalar, "日本", Mark{1, 0, 10, 13}, Mark{1, 2, 12, 19}},
				{Scalar, "語", Mark{1, 5, 15, 22}, Mark{1, 6, 16, 25}},
				{Scalar, "😀x", Mark{1, 8, 18, 27}, Mark{1, 10, 20, 32}},
			},
		},
		{
			name:  "CRLF: one line break, two characters, two bytes",
			input: "a: 1\r\nb:\r\n  - é\r\n",
			want: []span{
				{Scalar, "a", Mark{0, 0, 0, 0}, Mark{0, 1, 1, 1}},
				{Scalar, "1", Mark{0, 3, 3, 3}, Mark{0, 4, 4, 4}},
				{Scalar, "b", Mark{1, 0, 6, 6}, Mark{1, 1, 7, 7}},
				{Scalar, "é", Mark{2, 4, 14, 14}, Mark{2, 5, 15, 16}},
			},
		},
		{
			name: "CR alone and the Unicode line breaks NEL and LS",
			// \u0085 is two bytes, \u2028 three.
			input: "a: x\rb: y\u0085c: z\u2028d: w\n",
			want: []span{
				{Scalar, "a", Mark{0, 0, 0, 0}, Mark{0, 1, 1, 1}},
				{Scalar, "x", Mark{0, 3, 3, 3}, Mark{0, 4, 4, 4}},
				{Scalar, "b", Mark{1, 0, 5, 5}, Mark{1, 1, 6, 6}},
				{Scalar, "y", Mark{1, 3, 8, 8}, Mark{1, 4, 9, 9}},
				{Scalar, "c", Mark{2, 0, 10, 11}, Mark{2, 1, 11, 12}},
				{Scalar, "z", Mark{2, 3, 13, 14}, Mark{2, 4, 14, 15}},
				{Scalar, "d", Mark{3, 0, 15, 18}, Mark{3, 1, 16, 19}},
				{Scalar, "w", Mark{3, 3, 18, 21}, Mark{3, 4, 19, 22}},
			},
		},
		{
			name: "BOM: one column and one character, three bytes",
			// As in libyaml with an explicit UTF-8 encoding (Psych's case),
			// the BOM is skipped by the scanner and counts as a column.
			input: "\ufeffa: é\n",
			want: []span{
				{Scalar, "a", Mark{0, 1, 1, 3}, Mark{0, 2, 2, 4}},
				{Scalar, "é", Mark{0, 4, 4, 6}, Mark{0, 5, 5, 8}},
			},
		},
		{
			name:  "tab counts as one column",
			input: "a:\tb\n",
			want: []span{
				{Scalar, "a", Mark{0, 0, 0, 0}, Mark{0, 1, 1, 1}},
				{Scalar, "b", Mark{0, 3, 3, 3}, Mark{0, 4, 4, 4}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, err := Parse([]byte(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			var got []span
			for _, ev := range events {
				if ev.Type == Scalar {
					got = append(got, span{ev.Type, ev.Value, ev.Start, ev.End})
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d scalars, want %d: %+v", len(got), len(tt.want), got)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("scalar %d\n got: %+v\nwant: %+v", i, got[i], tt.want[i])
				}
				w := tt.want[i]
				if s := tt.input[w.start.Offset:w.end.Offset]; s != w.value {
					t.Errorf("scalar %d: input[%d:%d] = %q, want %q", i, w.start.Offset, w.end.Offset, s, w.value)
				}
			}
		})
	}
}

// TestDetectedBOM covers NewParserEncoding(AnyEncoding): libyaml's reader
// consumes a BOM it detects, so it takes no column, but Offset still counts
// its bytes.
func TestDetectedBOM(t *testing.T) {
	p := NewParserEncoding([]byte("\ufeffa: b\n"), AnyEncoding)
	var scalars []Event
	for {
		ev, err := p.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if ev.Type == StreamStart && ev.Encoding != UTF8 {
			t.Errorf("encoding = %v, want UTF8", ev.Encoding)
		}
		if ev.Type == Scalar {
			scalars = append(scalars, ev)
		}
	}
	if len(scalars) != 2 {
		t.Fatalf("got %d scalars", len(scalars))
	}
	if got, want := scalars[0].Start, (Mark{Line: 0, Column: 0, Index: 0, Offset: 3}); got != want {
		t.Errorf("key start = %+v, want %+v", got, want)
	}
	if got, want := scalars[1].Start, (Mark{Line: 0, Column: 3, Index: 3, Offset: 6}); got != want {
		t.Errorf("value start = %+v, want %+v", got, want)
	}
}

// TestUTF16 checks that Offset counts bytes of the UTF-16 input, not of the
// UTF-8 text libyaml decodes it to.
func TestUTF16(t *testing.T) {
	// BOM, then "é: 😀\n" in UTF-16LE.
	input := []byte{0xFF, 0xFE, 0xE9, 0x00, ':', 0, ' ', 0, 0x3D, 0xD8, 0x00, 0xDE, '\n', 0}
	events, err := Parse(input) // explicit UTF-8 would reject it
	if err == nil {
		t.Fatalf("parsing UTF-16 as UTF-8 succeeded: %+v", events)
	}
	p := NewParserEncoding(input, AnyEncoding)
	var scalars []Event
	for {
		ev, err := p.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if ev.Type == StreamStart && ev.Encoding != UTF16LE {
			t.Errorf("encoding = %v, want UTF16LE", ev.Encoding)
		}
		if ev.Type == Scalar {
			scalars = append(scalars, ev)
		}
	}
	if len(scalars) != 2 || scalars[0].Value != "é" || scalars[1].Value != "😀" {
		t.Fatalf("scalars = %+v", scalars)
	}
	if got, want := scalars[0].End, (Mark{Line: 0, Column: 1, Index: 1, Offset: 4}); got != want {
		t.Errorf("key end = %+v, want %+v", got, want)
	}
	if got, want := scalars[1].Start, (Mark{Line: 0, Column: 3, Index: 3, Offset: 8}); got != want {
		t.Errorf("value start = %+v, want %+v", got, want)
	}
	if got, want := scalars[1].End, (Mark{Line: 0, Column: 4, Index: 4, Offset: 12}); got != want {
		t.Errorf("value end = %+v, want %+v", got, want)
	}
}

// TestMarkConsistency checks, on every input of testdata/psych, that each
// event mark's byte offset is the position its line, column and index name.
func TestMarkConsistency(t *testing.T) {
	inputs, err := filepath.Glob(filepath.Join("testdata", "psych", "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range inputs {
		data, err := os.ReadFile(in)
		if err != nil {
			t.Fatal(err)
		}
		if msg := checkMarks(data); msg != "" {
			t.Errorf("%s: %s", filepath.Base(in), msg)
		}
	}
}

// checkMarks parses input and returns a description of the first mark that
// is inconsistent with the input, or "".
func checkMarks(input []byte) string {
	p := NewParser(input)
	for {
		ev, err := p.Next()
		if err != nil {
			var e *Error
			if errors.As(err, &e) && e.Kind == Internal {
				return "internal error: " + e.Problem
			}
			return ""
		}
		for _, m := range []Mark{ev.Start, ev.End} {
			if msg := checkMark(input, m); msg != "" {
				return ev.Type.String() + ": " + msg
			}
		}
	}
}

// checkMark recomputes line, column and index from m.Offset with libyaml's
// rules: CRLF, CR, LF, NEL, LS and PS break a line; CRLF is two characters.
// At the end of the stream libyaml forces a new line without consuming
// input, which is also accepted.
func checkMark(input []byte, m Mark) string {
	if m.Offset < 0 || m.Offset > len(input) {
		return "offset out of range: " + m.String()
	}
	line, col, idx := 0, 0, 0
	for i := 0; i < m.Offset; {
		r, w := utf8.DecodeRune(input[i:])
		switch {
		case r == '\r' && i+1 < len(input) && input[i+1] == '\n':
			line, col, idx = line+1, 0, idx+2
			w = 2
		case r == '\r' || r == '\n' || r == 0x85 || r == 0x2028 || r == 0x2029:
			line, col, idx = line+1, 0, idx+1
		default:
			col, idx = col+1, idx+1
		}
		i += w
	}
	if m.Line == line && m.Column == col && m.Index == idx {
		return ""
	}
	if m.Offset == len(input) && m.Line == line+1 && m.Column == 0 && m.Index == idx {
		return ""
	}
	return "mark " + m.String() + " is not at the position its offset names"
}

// FuzzParse checks that no input makes the parser panic, hang or report a
// mark that disagrees with its byte offset. The seed corpus is
// testdata/psych plus a few inputs below; it runs in a normal `go test`.
func FuzzParse(f *testing.F) {
	inputs, err := filepath.Glob(filepath.Join("testdata", "psych", "*.yml"))
	if err != nil {
		f.Fatal(err)
	}
	for _, in := range inputs {
		data, err := os.ReadFile(in)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	for _, s := range []string{"", "\xff", "\ufeff", "[", "{a: [b, {c: d}]}", "- - - -", "? ? ?", "&a *a", "!<", "%TAG", "\"\\U0010FFFF\"", "|-9\n x", "a:\n\t- b"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) > 64<<10 {
			t.Skip("inputs are bounded to 64 KiB")
		}
		done := make(chan string, 1)
		go func() { done <- checkMarks(input) }()
		select {
		case msg := <-done:
			if msg != "" {
				t.Fatalf("%q: %s", input, msg)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%q: parse did not finish in 10s", input)
		}
	})
}
