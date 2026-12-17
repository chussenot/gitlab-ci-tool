package libyaml

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

// compact renders events one per line, for readable expectations: the
// event, its start and end as line:column (0-based), and its fields.
func compact(events []Event) string {
	var b strings.Builder
	for _, ev := range events {
		fmt.Fprintf(&b, "%s %d:%d-%d:%d", ev.Type, ev.Start.Line, ev.Start.Column, ev.End.Line, ev.End.Column)
		if ev.Anchor != "" {
			fmt.Fprintf(&b, " &%s", ev.Anchor)
		}
		if ev.Tag != "" {
			fmt.Fprintf(&b, " <%s>", ev.Tag)
		}
		switch ev.Type {
		case DocumentStart:
			if ev.Version != nil {
				fmt.Fprintf(&b, " %%YAML %d.%d", ev.Version.Major, ev.Version.Minor)
			}
			for _, td := range ev.TagDirectives {
				fmt.Fprintf(&b, " %%TAG %s %s", td.Handle, td.Prefix)
			}
			fmt.Fprintf(&b, " implicit=%t", ev.Implicit)
		case DocumentEnd:
			fmt.Fprintf(&b, " implicit=%t", ev.Implicit)
		case Scalar:
			fmt.Fprintf(&b, " %q style=%d plain=%t quoted=%t", ev.Value, ev.ScalarStyle, ev.Implicit, ev.QuotedImplicit)
		case SequenceStart, MappingStart:
			fmt.Fprintf(&b, " style=%d implicit=%t", ev.CollectionStyle, ev.Implicit)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// TestEvents checks the event stream of representative documents through
// the exported API. Every expectation below was compared with the events
// Psych 5.2.2 / libyaml 0.2.5 emits for the same input (Psych::Parser with
// a handler; the same inputs are in testdata/psych as ev-api-*.yml, so
// TestPsychEvents re-checks them on every run).
func TestEvents(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{
			name:  "anchors, aliases and merge keys as plain scalars",
			input: "a: &x {k: v}\nb:\n  <<: *x\n  \"<<\": *x\n",
			want: `stream start 0:0-0:0
document start 0:0-0:0 implicit=true
mapping start 0:0-0:0 style=1 implicit=true
scalar 0:0-0:1 "a" style=1 plain=true quoted=false
mapping start 0:3-0:7 &x style=2 implicit=true
scalar 0:7-0:8 "k" style=1 plain=true quoted=false
scalar 0:10-0:11 "v" style=1 plain=true quoted=false
mapping end 0:11-0:12
scalar 1:0-1:1 "b" style=1 plain=true quoted=false
mapping start 2:2-2:2 style=1 implicit=true
scalar 2:2-2:4 "<<" style=1 plain=true quoted=false
alias 2:6-2:8 &x
scalar 3:2-3:6 "<<" style=3 plain=false quoted=true
alias 3:8-3:10 &x
mapping end 4:0-4:0
mapping end 4:0-4:0
document end 4:0-4:0 implicit=true
stream end 4:0-4:0
`,
		},
		{
			name:  "tags: core, local, verbatim, non-specific, and !reference",
			input: "- !!str 1\n- !custom x\n- !<tag:e.com,2000:t> y\n- ! z\n- !reference [.a, b]\n",
			want: `stream start 0:0-0:0
document start 0:0-0:0 implicit=true
sequence start 0:0-0:0 style=1 implicit=true
scalar 0:2-0:9 <tag:yaml.org,2002:str> "1" style=1 plain=false quoted=false
scalar 1:2-1:11 <!custom> "x" style=1 plain=false quoted=false
scalar 2:2-2:23 <tag:e.com,2000:t> "y" style=1 plain=false quoted=false
scalar 3:2-3:5 <!> "z" style=1 plain=true quoted=false
sequence start 4:2-4:14 <!reference> style=2 implicit=false
scalar 4:14-4:16 ".a" style=1 plain=true quoted=false
scalar 4:18-4:19 "b" style=1 plain=true quoted=false
sequence end 4:19-4:20
sequence end 5:0-5:0
document end 5:0-5:0 implicit=true
stream end 5:0-5:0
`,
		},
		{
			name:  "directives and explicit document markers",
			input: "%YAML 1.1\n%TAG !e! tag:e.com,2000:\n--- !e!m\nk: v\n...\n",
			want: `stream start 0:0-0:0
document start 0:0-2:3 %YAML 1.1 %TAG !e! tag:e.com,2000: implicit=false
mapping start 2:4-3:0 <tag:e.com,2000:m> style=1 implicit=false
scalar 3:0-3:1 "k" style=1 plain=true quoted=false
scalar 3:3-3:4 "v" style=1 plain=true quoted=false
mapping end 4:0-4:0
document end 4:0-4:3 implicit=false
stream end 5:0-5:0
`,
		},
		{
			name:  "multi-document stream",
			input: "a\n--- b\n---\n...\n",
			want: `stream start 0:0-0:0
document start 0:0-0:0 implicit=true
scalar 0:0-0:1 "a" style=1 plain=true quoted=false
document end 1:0-1:0 implicit=true
document start 1:0-1:3 implicit=false
scalar 1:4-1:5 "b" style=1 plain=true quoted=false
document end 2:0-2:0 implicit=true
document start 2:0-2:3 implicit=false
scalar 3:0-3:0 "" style=1 plain=true quoted=false
document end 3:0-3:3 implicit=false
stream end 4:0-4:0
`,
		},
		{
			name:  "scalar styles",
			input: "- plain\n- 'single'\n- \"double\"\n- |\n  literal\n- >-\n  folded\n  text\n",
			want: `stream start 0:0-0:0
document start 0:0-0:0 implicit=true
sequence start 0:0-0:0 style=1 implicit=true
scalar 0:2-0:7 "plain" style=1 plain=true quoted=false
scalar 1:2-1:10 "single" style=2 plain=false quoted=true
scalar 2:2-2:10 "double" style=3 plain=false quoted=true
scalar 3:2-5:0 "literal\n" style=4 plain=false quoted=true
scalar 5:2-8:0 "folded text" style=5 plain=false quoted=true
sequence end 8:0-8:0
document end 8:0-8:0 implicit=true
stream end 8:0-8:0
`,
		},
		{
			name:  "empty stream",
			input: "",
			want: `stream start 0:0-0:0
stream end 0:0-0:0
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, err := Parse([]byte(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			if got := compact(events); got != tt.want {
				t.Errorf("events of %q\n got:\n%s\nwant:\n%s", tt.input, got, tt.want)
			}
		})
	}
}

// TestErrors checks the fields of syntax errors. Kind, Problem, Context,
// ProblemMark, ContextMark (index:line:column), ProblemOffset and
// ProblemValue were compared with C libyaml 0.2.5
// (testdata/libyaml-events.c); the message with Psych 5.2.2's
// Psych::SyntaxError#message (testdata/psych/err-*.json).
func TestErrors(t *testing.T) {
	m := func(index, line, column int) Mark {
		return Mark{Line: line, Column: column, Index: index, Offset: index}
	}
	tests := []struct {
		input       string
		kind        ErrorKind
		problem     string
		problemMark Mark
		context     string
		contextMark Mark
		hasContext  bool
		offset      int // ProblemOffset
		value       int // ProblemValue
		message     string
	}{
		{"a:\n\tb: c\n", ScannerError, "found character that cannot start any token", m(3, 1, 0),
			"while scanning for the next token", m(3, 1, 0), true, 0, 0,
			"(<unknown>): found character that cannot start any token while scanning for the next token at line 2 column 1"},
		{"-\tb\n", ScannerError, "found character that cannot start any token", m(1, 0, 1),
			"while scanning for the next token", m(1, 0, 1), true, 0, 0,
			"(<unknown>): found character that cannot start any token while scanning for the next token at line 1 column 2"},
		{"a: b: c\n", ScannerError, "mapping values are not allowed in this context", m(4, 0, 4),
			"", m(4, 0, 4), true, 0, 0,
			"(<unknown>): mapping values are not allowed in this context at line 1 column 5"},
		{"a: [b, c\nd: e\n", ParserError, "did not find expected ',' or ']'", m(10, 1, 1),
			"while parsing a flow sequence", m(3, 0, 3), true, 0, 0,
			"(<unknown>): did not find expected ',' or ']' while parsing a flow sequence at line 1 column 4"},
		{"a: 'b\n", ScannerError, "found unexpected end of stream", m(6, 1, 0),
			"while scanning a quoted scalar", m(3, 0, 3), true, 0, 0,
			"(<unknown>): found unexpected end of stream while scanning a quoted scalar at line 1 column 4"},
		{"a: \"\\q\"\n", ScannerError, "found unknown escape character", m(4, 0, 4),
			"while parsing a quoted scalar", m(3, 0, 3), true, 0, 0,
			"(<unknown>): found unknown escape character while parsing a quoted scalar at line 1 column 4"},
		{"a: b\n- c\n", ParserError, "did not find expected key", m(5, 1, 0),
			"while parsing a block mapping", m(0, 0, 0), true, 0, 0,
			"(<unknown>): did not find expected key while parsing a block mapping at line 1 column 1"},
		{"a: 1\nb\nc: 2\n", ScannerError, "could not find expected ':'", m(7, 2, 0),
			"while scanning a simple key", m(5, 1, 0), true, 0, 0,
			"(<unknown>): could not find expected ':' while scanning a simple key at line 2 column 1"},
		{"%YAML 1.1\n%YAML 1.1\n---\na\n", ParserError, "found duplicate %YAML directive", m(10, 1, 0),
			"", Mark{}, false, 0, 0,
			"(<unknown>): found duplicate %YAML directive at line 1 column 1"},
		{"a: !x!y z\n", ParserError, "found undefined tag handle", m(3, 0, 3),
			"while parsing a node", m(3, 0, 3), true, 0, 0,
			"(<unknown>): found undefined tag handle while parsing a node at line 1 column 4"},
		{"a: & b\n", ScannerError, "did not find expected alphabetic or numeric character", m(4, 0, 4),
			"while scanning an anchor", m(3, 0, 3), true, 0, 0,
			"(<unknown>): did not find expected alphabetic or numeric character while scanning an anchor at line 1 column 4"},
		{"a: |0\n  x\n", ScannerError, "found an indentation indicator equal to 0", m(4, 0, 4),
			"while scanning a block scalar", m(3, 0, 3), true, 0, 0,
			"(<unknown>): found an indentation indicator equal to 0 while scanning a block scalar at line 1 column 4"},
		{"--- a\nb: c\n", ScannerError, "mapping values are not allowed in this context", m(7, 1, 1),
			"", m(7, 1, 1), true, 0, 0,
			"(<unknown>): mapping values are not allowed in this context at line 2 column 2"},
		{"%YAML 1.1\na: 1\n", ParserError, "did not find expected <document start>", m(10, 1, 0),
			"", Mark{}, false, 0, 0,
			"(<unknown>): did not find expected <document start> at line 1 column 1"},
		{"a: \xff\n", ReaderError, "invalid leading UTF-8 octet", Mark{},
			"", Mark{}, false, 3, 255,
			"(<unknown>): invalid leading UTF-8 octet at line 1 column 1"},
		{"a: \x01\n", ReaderError, "control characters are not allowed", Mark{},
			"", Mark{}, false, 3, 1,
			"(<unknown>): control characters are not allowed at line 1 column 1"},
		{"a: [b:]\n", ScannerError, "found unexpected ':'", m(5, 0, 5),
			"while scanning a plain scalar", m(4, 0, 4), true, 0, 0,
			"(<unknown>): found unexpected ':' while scanning a plain scalar at line 1 column 5"},
		{"a: ![x] b\n", ScannerError, "did not find expected whitespace or line break", m(4, 0, 4),
			"while scanning a tag", m(3, 0, 3), true, 0, 0,
			"(<unknown>): did not find expected whitespace or line break while scanning a tag at line 1 column 4"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			_, err := Parse([]byte(tt.input))
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("err = %v, want *Error", err)
			}
			if e.Kind != tt.kind || e.Problem != tt.problem || e.Context != tt.context {
				t.Errorf("got %v %q %q, want %v %q %q", e.Kind, e.Problem, e.Context, tt.kind, tt.problem, tt.context)
			}
			if e.ProblemMark != tt.problemMark {
				t.Errorf("problem mark = %+v, want %+v", e.ProblemMark, tt.problemMark)
			}
			if e.ContextMark != tt.contextMark || e.HasContextMark != tt.hasContext {
				t.Errorf("context mark = %+v (%t), want %+v (%t)", e.ContextMark, e.HasContextMark, tt.contextMark, tt.hasContext)
			}
			if e.ProblemOffset != tt.offset || e.ProblemValue != tt.value {
				t.Errorf("problem offset, value = %d, %d; want %d, %d", e.ProblemOffset, e.ProblemValue, tt.offset, tt.value)
			}
			if got := e.Error(); got != tt.message {
				t.Errorf("message\n got: %s\nwant: %s", got, tt.message)
			}
		})
	}
}

func TestPsychMessageWithFile(t *testing.T) {
	_, err := Parse([]byte("a: b: c\n"))
	var e *Error
	if !errors.As(err, &e) {
		t.Fatal(err)
	}
	// Psych.parse(yaml, filename: "templates/bad.yml") prints the file name
	// in place of <unknown> (research/yaml-and-interpolation.md §A).
	want := "(templates/bad.yml): mapping values are not allowed in this context at line 1 column 5"
	if got := e.PsychMessage("templates/bad.yml"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNextAfterEndAndError(t *testing.T) {
	p := NewParser([]byte("a"))
	for {
		_, err := p.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("Next after the end = %v, want io.EOF", err)
	}

	p = NewParser([]byte("[a"))
	var first error
	for first == nil {
		_, first = p.Next()
	}
	if _, again := p.Next(); !errors.Is(again, first) {
		t.Errorf("Next after an error = %v, want the same error %v", again, first)
	}
}

// TestDepthLimit documents a divergence kept from upstream: the port stops
// at 10000 nested flow collections (and 10000 block indentation levels)
// with "exceeded max depth", where libyaml 0.2.5 has no limit. GitLab
// rejects far shallower documents after parsing (its depth limit is 100),
// so the difference only changes which error such a file gets.
func TestDepthLimit(t *testing.T) {
	_, err := Parse([]byte(strings.Repeat("[", 10001)))
	var e *Error
	if !errors.As(err, &e) || e.Problem != "exceeded max depth of 10000" || e.Context != "while increasing flow level" {
		t.Fatalf("err = %v, want the depth limit error", err)
	}
	if _, err := Parse([]byte(strings.Repeat("[", 10000) + strings.Repeat("]", 10000))); err != nil {
		t.Errorf("10000 levels: %v", err)
	}
}
