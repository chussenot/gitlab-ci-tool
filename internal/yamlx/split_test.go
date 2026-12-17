package yamlx

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"testing"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

const defaultMaxYAMLSize = 2 * 1024 * 1024

// splitGolden is testdata/split_golden.json, written by gen_goldens.rb from
// GitLab's own MultiDocYaml and Ci::Config::Yaml::Loader.
type splitGolden struct {
	Cases []struct {
		Name       string   `json:"name"`
		Input      *string  `json:"input"`
		InputB64   string   `json:"input_b64"`
		MaxSize    int64    `json:"max_yaml_size_bytes"`
		Raw        []string `json:"raw"`
		Pieces     []string `json:"pieces"`
		SplitError string   `json:"split_error"`
		Facts      []facts  `json:"facts"`
		Result     struct {
			Error     *string `json:"error"`
			Uncaught  string  `json:"uncaught"`
			HasHeader bool    `json:"has_header"`
			Docs      int     `json:"docs"`
			Content   string  `json:"content"`
		} `json:"result"`
	} `json:"cases"`
}

type facts struct {
	Error     *string `json:"error"`
	Uncaught  string  `json:"uncaught"`
	Blank     bool    `json:"blank"`
	Hash      bool    `json:"hash"`
	TooBig    bool    `json:"too_big"`
	Spec      bool    `json:"spec"`
	LoadError *string `json:"load_error"`
}

func loadSplitGolden(t testing.TB) splitGolden {
	t.Helper()
	b, err := os.ReadFile("testdata/split_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g splitGolden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Cases) < 100 {
		t.Fatalf("golden has %d cases", len(g.Cases))
	}
	return g
}

func goldenInput(t testing.TB, in *string, b64 string) []byte {
	t.Helper()
	if in != nil {
		return []byte(*in)
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSplitGolden(t *testing.T) {
	for _, c := range loadSplitGolden(t).Cases {
		t.Run(c.Name, func(t *testing.T) {
			data := goldenInput(t, c.Input, c.InputB64)
			limit := c.MaxSize
			if limit == 0 {
				limit = defaultMaxYAMLSize
			}
			pieces, err := Split(data, limit)
			if c.SplitError != "" {
				if !errors.Is(err, ErrInvalidUTF8) {
					t.Fatalf("Split error = %v, GitLab raised %s", err, c.SplitError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(pieces))
			for i := range pieces {
				got[i] = string(pieces[i].Text)
			}
			if !equalStrings(got, c.Pieces) {
				t.Fatalf("pieces\n got %q\nwant %q", got, c.Pieces)
			}
			glued := len(pieces) > 0 && pieces[0].Glued
			if glued != (len(c.Raw) != len(c.Pieces)) {
				t.Errorf("glued = %v, Ruby raw %q", glued, c.Raw)
			}
			checkPieces(t, data, pieces)
		})
	}
}

// fakeDoc is a document as Ruby described it in a golden's facts.
type fakeDoc struct{ f facts }

func (d fakeDoc) Blank() bool { return d.f.Blank }
func (d fakeDoc) Check() error {
	if d.f.LoadError != nil {
		return &FormatError{Code: diag.YAMLInvalidFormat, Message: *d.f.LoadError}
	}
	return nil
}
func (d fakeDoc) HasSpec() bool { return d.f.Spec }

// TestLoadGolden replays GitLab's per-piece outcomes through Load and checks
// that the order of checks, the blank rule and the header rule give GitLab's
// result for the whole file.
func TestLoadGolden(t *testing.T) {
	for _, c := range loadSplitGolden(t).Cases {
		if c.SplitError != "" {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			data := goldenInput(t, c.Input, c.InputB64)
			limit := c.MaxSize
			if limit == 0 {
				limit = defaultMaxYAMLSize
			}
			parse := func(p *Piece) (fakeDoc, error) {
				f := c.Facts[p.Index]
				if f.Uncaught != "" {
					t.Fatalf("piece %d raised %s in GitLab", p.Index, f.Uncaught)
				}
				if f.Error != nil {
					if *f.Error == "The provided YAML is too big" {
						t.Fatalf("parse called on piece %d, which GitLab rejects before parsing", p.Index)
					}
					return fakeDoc{}, &FormatError{Code: diag.YAMLSyntax, Message: *f.Error}
				}
				return fakeDoc{f}, nil
			}
			res, err := Load(data, limit, parse)
			if c.Result.Uncaught != "" {
				t.Fatalf("GitLab raised %s", c.Result.Uncaught)
			}
			if c.Result.Error != nil {
				if err == nil || err.Error() != *c.Result.Error {
					t.Fatalf("Load error = %v, want %q", err, *c.Result.Error)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load error = %v, want %s", err, c.Result.Content)
			}
			if len(res.Docs) != c.Result.Docs || res.HasHeader() != c.Result.HasHeader {
				t.Fatalf("docs = %d, header = %v; GitLab: %d, %v", len(res.Docs), res.HasHeader(), c.Result.Docs, c.Result.HasHeader)
			}
			switch {
			case c.Result.Docs == 0 && (res.Content != -1 || c.Result.Content != "{}"):
				t.Errorf("content = %d with no documents; GitLab %s", res.Content, c.Result.Content)
			case c.Result.Docs > 0 && c.Result.HasHeader && res.Content != c.Result.Docs-1:
				t.Errorf("content = %d, want the last document", res.Content)
			case c.Result.Docs > 0 && !c.Result.HasHeader && res.Content != 0:
				t.Errorf("content = %d, want the first document", res.Content)
			}
		})
	}
}

func TestLoadRawSizeIsCheckedBeforeParsing(t *testing.T) {
	calls := 0
	parse := func(*Piece) (fakeDoc, error) {
		calls++
		return fakeDoc{facts{Hash: true}}, nil
	}
	_, err := Load([]byte("a: 1\n---\nb: 1234567890\n"), 12, parse)
	var fe *FormatError
	if !errors.As(err, &fe) || fe.Code != diag.YAMLRawSize || fe.Message != "The provided YAML is too big" {
		t.Fatalf("err = %#v", err)
	}
	if calls != 1 {
		t.Fatalf("parse called %d times, want 1 (the first piece)", calls)
	}
}

func TestLoadUnrescuedErrorPassesThrough(t *testing.T) {
	boom := errors.New("NoMethodError")
	_, err := Load([]byte("a: 1\n"), defaultMaxYAMLSize, func(*Piece) (fakeDoc, error) { return fakeDoc{}, boom })
	if err != boom { //nolint:errorlint // identity is the point
		t.Fatalf("err = %v", err)
	}
	if _, err := Load([]byte("a: caf\xE9\n"), defaultMaxYAMLSize, func(*Piece) (fakeDoc, error) { return fakeDoc{}, nil }); !errors.Is(err, ErrInvalidUTF8) {
		t.Fatalf("invalid UTF-8: err = %v", err)
	}
}

// TestMarkPositions maps the positions GitLab reports, relative to a piece,
// back to the file.
func TestMarkPositions(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		piece     int
		mark      Mark // as libyaml reports it: Psych's line and column minus one
		line, col int  // in the file
		real      bool
	}{
		// Spec: "(<unknown>): mapping values are not allowed in this context at line 2 column 4".
		{"indented body after a leading divider", "---\n  a: 1\n  b: 2", 1, Mark{Line: 1, Column: 3}, 3, 4, true},
		// "... while parsing a flow sequence at line 2 column 11" for the second piece.
		{"error in the second document", "spec: {}\n---\njob:\n  script: [a\n", 1, Mark{Line: 1, Column: 10}, 4, 11, true},
		{"piece start mid-line", "--- a: 1\n--- b: 2\n", 2, Mark{Line: 0, Column: 1}, 2, 6, true},
		{"glued piece, first part", "%YAML 1.1\n---   \n\n  a: 1\n", 0, Mark{Line: 0, Column: 1}, 1, 2, true},
		{"glued piece, synthetic divider", "%YAML 1.1\n---   \n\n  a: 1\n", 0, Mark{Line: 1, Column: 2}, 2, 1, false},
		{"glued piece, second part", "%YAML 1.1\n---   \n\n  a: 1\n", 0, Mark{Line: 2, Column: 1}, 4, 4, true},
		{"byte order mark of a later piece", "a: 1\n---\n\uFEFF  b: [\n", 1, Mark{Line: 0, Column: 2}, 3, 4, true},
		{"byte order mark of the file", "\uFEFFa: [\n", 0, Mark{Line: 0, Column: 3}, 1, 4, true},
		{"multi-byte columns", "a: 1\n---\néé: [x\n", 1, Mark{Line: 0, Column: 4}, 3, 5, true},
		{"CRLF counts as one break", "a: 1\r\n---\r\nb: 1\r\nc: [\r\n", 1, Mark{Line: 1, Column: 3}, 4, 4, true},
		{"mark past the end", "a: [\n", 0, Mark{Line: 7, Column: 0}, 2, 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(tt.in)
			pieces, err := Split(data, defaultMaxYAMLSize)
			if err != nil {
				t.Fatal(err)
			}
			p := &pieces[tt.piece]
			_, inDoc := p.MarkOffset(tt.mark)
			pos := NewLocator(3, data).MarkPos(p, tt.mark)
			if int(pos.Line) != tt.line || int(pos.Col) != tt.col || inDoc != tt.real || pos.Doc != 3 {
				t.Fatalf("pos = %v (real %v), want %d:%d (real %v)", pos, inDoc, tt.line, tt.col, tt.real)
			}
		})
	}
}

func TestPieceSource(t *testing.T) {
	pieces, err := Split([]byte("a: 1\n---\n\n   b: 2\n"), defaultMaxYAMLSize)
	if err != nil {
		t.Fatal(err)
	}
	p := &pieces[1]
	if s := p.Source(); s.Offset != 13 || s.Line != 4 || p.Column != 4 {
		t.Fatalf("source = %+v, column %d", s, p.Column)
	}
}

func TestHeaderUnsupported(t *testing.T) {
	d := HeaderUnsupported(prov.Path{}, nil)
	if d.Code != diag.TOOLUnsupported || d.Feature != "header.spec" || d.Stage != prov.StageLoaded {
		t.Fatalf("d = %+v", d)
	}
	var l diag.List
	l.Add(d)
	if !l.Incomplete() {
		t.Fatal("a header must make the result incomplete")
	}
}

// dividerRE is MULTI_DOC_DIVIDER in Go syntax; Go's (?m)^ also matches only
// after "\n", and \s in Go lacks \v, so the class is spelt out.
var dividerRE = regexp.MustCompile(`(?m)^---[ \t\n\v\f\r]+`)

// checkPieces checks the invariants of a split of data: pieces tile the
// document with dividers between them, segments map Text to the document
// byte for byte, and every character of a body maps back to itself.
func checkPieces(t testing.TB, data []byte, pieces []Piece) {
	t.Helper()
	if len(data) == 0 {
		if len(pieces) != 0 {
			t.Fatalf("empty input gave %d pieces", len(pieces))
		}
		return
	}
	if len(pieces) == 0 || len(pieces) > MaxDocuments+1 {
		t.Fatalf("%d pieces", len(pieces))
	}
	if pieces[0].Offset != 0 || pieces[len(pieces)-1].End != len(data) {
		t.Fatalf("pieces span [%d,%d) of %d bytes", pieces[0].Offset, pieces[len(pieces)-1].End, len(data))
	}
	isDivider := func(s, e int) bool {
		loc := dividerRE.FindIndex(data[s:e])
		return loc != nil && loc[0] == 0 && loc[1] == e-s && (s == 0 || data[s-1] == '\n')
	}
	loc := NewLocator(0, data)
	for i := range pieces {
		p := &pieces[i]
		if p.Index != i {
			t.Fatalf("piece %d has Index %d", i, p.Index)
		}
		if i > 0 && !isDivider(pieces[i-1].End, p.Offset) {
			t.Fatalf("%q between pieces %d and %d is not a divider", data[pieces[i-1].End:p.Offset], i-1, i)
		}
		if pos := loc.Pos(p.Offset); int(pos.Line) != p.Line || int(pos.Col) != p.Column {
			t.Fatalf("piece %d at %d:%d, locator says %v", i, p.Line, p.Column, pos)
		}
		next := 0
		for j, s := range p.Segments {
			if s.Text != next {
				t.Fatalf("piece %d segment %d starts at %d, want %d", i, j, s.Text, next)
			}
			next += s.Len
			switch {
			case s.Synthetic:
				if string(p.Text[s.Text:s.Text+s.Len]) != gluedDivider || j != 1 {
					t.Fatalf("piece %d: bad synthetic segment %+v", i, s)
				}
				if !isDivider(s.Offset, p.Segments[2].Offset) {
					t.Fatalf("piece %d: glued divider %q is not a divider", i, data[s.Offset:p.Segments[2].Offset])
				}
			case !bytes.Equal(p.Text[s.Text:s.Text+s.Len], data[s.Offset:s.Offset+s.Len]):
				t.Fatalf("piece %d segment %d does not match the document", i, j)
			}
		}
		if next != len(p.Text) {
			t.Fatalf("piece %d: segments cover %d of %d bytes", i, next, len(p.Text))
		}
		// Every character of the body, addressed by a libyaml mark, maps back
		// to the same character in the document (quadratic: small bodies only).
		body := p.Body()
		if len(body) > 512 {
			continue
		}
		skip := len(p.Text) - len(body)
		line, col := 0, 0
		for k := 0; k < len(body); {
			off, inDoc := p.MarkOffset(Mark{Line: line, Column: col})
			if want, wantReal := p.TextOffset(k + skip); off != want || inDoc != wantReal {
				t.Fatalf("piece %d: mark %d:%d -> %d, text offset %d -> %d", i, line, col, off, k, want)
			}
			if n := breakLen(body[k:]); n > 0 {
				k += n
				line, col = line+1, 0
				continue
			}
			_, w := utf8.DecodeRune(body[k:])
			k += w
			col++
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// referenceSplit is Ruby's split(/^---\s+/, 3) through Go's regexp.
func referenceSplit(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	var out []string
	start := 0
	for _, m := range dividerRE.FindAllIndex(data, MaxDocuments) {
		out = append(out, string(data[start:m[0]]))
		start = m[1]
	}
	return append(out, string(data[start:]))
}

func FuzzSplit(f *testing.F) {
	for _, c := range loadSplitGolden(f).Cases {
		f.Add(goldenInput(f, c.Input, c.InputB64), int64(defaultMaxYAMLSize))
	}
	f.Add([]byte("%YAML 1.1\n---\n"), int64(5))
	f.Fuzz(func(t *testing.T, data []byte, limit int64) {
		pieces, err := Split(data, limit)
		if !utf8.Valid(data) {
			if !errors.Is(err, ErrInvalidUTF8) {
				t.Fatalf("invalid UTF-8 accepted: %v", err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		checkPieces(t, data, pieces)
		ref := referenceSplit(data)
		var got []string
		for i := range pieces {
			p := &pieces[i]
			if p.Glued {
				got = append(got, string(data[p.Segments[0].Offset:p.Segments[0].Offset+p.Segments[0].Len]),
					string(data[p.Segments[2].Offset:p.End]))
				continue
			}
			got = append(got, string(p.Text))
		}
		if !equalStrings(got, ref) {
			t.Fatalf("fields %q, regexp split %q", got, ref)
		}
	})
}
