package libyaml

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLibyamlDifferential compares this package with C libyaml 0.2.5 on a
// directory of inputs recorded with testdata/libyaml-events.c, named by
// LIBYAML_C_DIR. It is skipped otherwise (it needs a C compiler and the
// libyaml library). Unlike Psych, the C program shows every field of a
// mark (character index, line, column) and of an error (problem mark,
// problem value), so this is the comparison those fields were checked with.
func TestLibyamlDifferential(t *testing.T) {
	dir := os.Getenv("LIBYAML_C_DIR")
	if dir == "" {
		t.Skip("LIBYAML_C_DIR is not set")
	}
	inputs, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range inputs {
		name := strings.TrimSuffix(filepath.Base(in), ".yml")
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(strings.TrimSuffix(in, ".yml") + ".libyaml.txt")
			if err != nil {
				t.Fatal(err)
			}
			got := cDump(data)
			if got != string(want) {
				g, w := strings.Split(got, "\n"), strings.Split(string(want), "\n")
				for i := range g {
					if i >= len(w) || g[i] != w[i] {
						wl := "<none>"
						if i < len(w) {
							wl = w[i]
						}
						t.Fatalf("differs from C libyaml at line %d\n got: %s\nwant: %s", i+1, g[i], wl)
					}
				}
				t.Fatalf("C libyaml has more lines: %s", w[len(g)])
			}
		})
	}
}

// cDump renders the events and error of input as libyaml-events.c does.
func cDump(input []byte) string {
	var b strings.Builder
	m := func(m Mark) { fmt.Fprintf(&b, " %d:%d:%d", m.Index, m.Line, m.Column) }
	s := func(name, v string, present bool) {
		fmt.Fprintf(&b, " %s=", name)
		if !present {
			b.WriteString("-")
			return
		}
		b.WriteByte('"')
		for i := 0; i < len(v); i++ {
			c := v[i]
			if c == '"' || c == '\\' || c < 0x20 || c >= 0x7f {
				fmt.Fprintf(&b, "\\x%02x", c)
			} else {
				b.WriteByte(c)
			}
		}
		b.WriteByte('"')
	}
	b2i := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	p := NewParser(input)
	for {
		ev, err := p.Next()
		if err != nil {
			var e *Error
			if errors.As(err, &e) {
				fmt.Fprintf(&b, "ERR kind=%d", int(e.Kind))
				s("problem", e.Problem, e.Problem != "")
				m(e.ProblemMark)
				fmt.Fprintf(&b, " offset=%d value=%d", e.ProblemOffset, e.ProblemValue)
				s("context", e.Context, e.Context != "")
				m(e.ContextMark)
				b.WriteByte('\n')
			}
			return b.String()
		}
		fmt.Fprintf(&b, "%d", int(ev.Type))
		m(ev.Start)
		m(ev.End)
		switch ev.Type {
		case Alias:
			s("anchor", ev.Anchor, true)
		case Scalar:
			s("anchor", ev.Anchor, ev.Anchor != "")
			s("tag", ev.Tag, ev.Tag != "")
			s("value", ev.Value, true)
			fmt.Fprintf(&b, " plain=%d quoted=%d style=%d", b2i(ev.Implicit), b2i(ev.QuotedImplicit), int(ev.ScalarStyle))
		case SequenceStart, MappingStart:
			s("anchor", ev.Anchor, ev.Anchor != "")
			s("tag", ev.Tag, ev.Tag != "")
			fmt.Fprintf(&b, " implicit=%d style=%d", b2i(ev.Implicit), int(ev.CollectionStyle))
		case DocumentStart:
			fmt.Fprintf(&b, " implicit=%d", b2i(ev.Implicit))
			if ev.Version != nil {
				fmt.Fprintf(&b, " version=%d.%d", ev.Version.Major, ev.Version.Minor)
			}
			for _, td := range ev.TagDirectives {
				s("handle", td.Handle, true)
				s("prefix", td.Prefix, true)
			}
		case DocumentEnd:
			fmt.Fprintf(&b, " implicit=%d", b2i(ev.Implicit))
		case StreamStart:
			fmt.Fprintf(&b, " encoding=%d", int(ev.Encoding))
		}
		b.WriteByte('\n')
		if ev.Type == StreamEnd {
			return b.String()
		}
	}
}
