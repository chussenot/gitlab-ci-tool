package yamlx

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// firstDocError parses body as Psych.parse does: events up to the first
// document's end (Psych returns there, so later documents are never read).
func firstDocError(body []byte) *libyaml.Error {
	p := libyaml.NewParser(body)
	for {
		ev, err := p.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			var le *libyaml.Error
			if !errors.As(err, &le) {
				le = &libyaml.Error{Problem: err.Error()}
			}
			return le
		}
		if ev.Type == libyaml.DocumentEnd {
			return nil
		}
	}
}

func syntaxErrorOf(e *libyaml.Error, file string) *SyntaxError {
	return &SyntaxError{
		File: file, Problem: e.Problem, Context: e.Context,
		ContextMark: Mark(e.ContextMark), ProblemMark: Mark(e.ProblemMark), Offset: e.ProblemOffset,
	}
}

// TestLibyamlSyntaxErrorsEndToEnd runs the vendored libyaml on every golden
// piece and checks that SyntaxError and Rescue give GitLab's message for it,
// byte for byte, and that a piece GitLab parses without error parses here
// too. It is the first measure of the YAML-error comparison policy (gct-cm4).
func TestLibyamlSyntaxErrorsEndToEnd(t *testing.T) {
	for _, c := range loadSplitGolden(t).Cases {
		if c.SplitError != "" {
			continue
		}
		data := goldenInput(t, c.Input, c.InputB64)
		pieces, err := Split(data, defaultMaxYAMLSize, false)
		if err != nil {
			t.Fatal(err)
		}
		for i := range pieces {
			f := c.Facts[i]
			want := ""
			if f.Error != nil && (strings.HasPrefix(*f.Error, "(<unknown>): ") || *f.Error == "Invalid configuration format") {
				want = *f.Error
			}
			if f.Error != nil && want == "" {
				continue // a size, class or alias error: not libyaml's
			}
			le := firstDocError(pieces[i].Body())
			got := ""
			if le != nil {
				got = Rescue(syntaxErrorOf(le, ""), pieces[i].Text).Error()
			}
			if got != want {
				t.Errorf("%s piece %d:\n got %q\nwant %q", c.Name, i, got, want)
			}
		}
	}
	b, err := os.ReadFile("testdata/psych_errors_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g errorsGolden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	for _, c := range g.Cases {
		if c.Synthetic {
			continue
		}
		raw := goldenInput(t, c.Input, c.InputB64)
		body := []byte(strings.TrimPrefix(string(raw), "\uFEFF"))
		le := firstDocError(body)
		switch {
		case le == nil && c.Message != nil:
			t.Errorf("%q: no error, Psych says %q", raw, *c.Message)
		case le != nil && c.Message == nil:
			t.Errorf("%q: error %v, Psych parsed it", raw, le)
		case le != nil:
			se := syntaxErrorOf(le, str(c.File))
			if se.Error() != *c.Message || se.Offset != c.Offset {
				t.Errorf("%q:\n got %q (offset %d)\nwant %q (offset %d)", raw, se.Error(), se.Offset, *c.Message, c.Offset)
			}
			if got := Rescue(se, raw).Error(); got != str(c.GitLab) {
				t.Errorf("%q: GitLab message %q, want %q", raw, got, str(c.GitLab))
			}
		}
	}
}
