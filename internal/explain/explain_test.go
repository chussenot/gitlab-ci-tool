package explain

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

var update = flag.Bool("update", false, "rewrite the JSON goldens in testdata/")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden; got:\n%s", path, got)
	}
}

func mustExplain(t *testing.T, path string) *Explanation {
	t.Helper()
	root, g := threeFiles(t)
	e, err := Explain(root, g, path)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// The acceptance criterion of gct-zi8 and the explain scenario of the cli
// spec: golang:1.25 written at .gitlab-ci.yml:4:10, overriding alpine from
// templates/base.yml:2:10 via extends .go-template → .base-template, with the
// include chain of templates/base.yml.
func TestExplainThreeFileImage(t *testing.T) {
	e := mustExplain(t, "build.image")
	if e.Value != `"golang:1.25"` || e.Kind != "str" || e.Pointer != "/build/image" {
		t.Errorf("value %s kind %s pointer %s", e.Value, e.Kind, e.Pointer)
	}
	if len(e.Origins) != 1 || e.Origins[0].Pos.String() != ".gitlab-ci.yml:4:10" {
		t.Fatalf("origins %+v", e.Origins)
	}
	if len(e.Overrides) != 1 {
		t.Fatalf("overrides %+v", e.Overrides)
	}
	ov := e.Overrides[0]
	if ov.Value != "alpine" || ov.Cause != "extends" || ov.Lost.Origins[0].Pos.String() != "templates/base.yml:2:10" {
		t.Errorf("override %+v", ov)
	}
	if got := chainText(ov.Lost.Origins[0].Includes); got != "templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])" {
		t.Errorf("include chain %s", got)
	}
	if got := chainLinks(ov.Lost.Steps[0].Chain); got != "build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)" {
		t.Errorf("extends chain %s", got)
	}

	want := `build.image = "golang:1.25"
  written at  .gitlab-ci.yml:4:10
  overrides   "alpine" (by extends at .gitlab-ci.yml:4:10)
    written at  templates/base.yml:2:10
    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
    via         extends .go-template → .base-template (templates/language.yml:3:12)
derivation
  extended override .gitlab-ci.yml:4:10-4:21 {by extends, doc0 over [doc2]}
    loaded parse .gitlab-ci.yml:4:10-4:21 {lexeme "golang:1.25" style plain tag !!str}
    overrides:
      extended extends .gitlab-ci.yml:3:12-3:24 {build → .go-template → .base-template}
        extended extends templates/language.yml:3:12-3:26 {.go-template → .base-template}
          loaded parse templates/base.yml:2:10-2:16 {lexeme "alpine" style plain tag !!str}
`
	if got := e.Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
	j, err := e.JSON()
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "explain-build-image.json", j)
}

func TestExplainInheritedTags(t *testing.T) {
	e := mustExplain(t, "build.tags")
	if e.Value != `["docker"]` || len(e.Overrides) != 0 {
		t.Fatalf("%+v", e)
	}
	if len(e.Steps) != 2 || e.Steps[0].Op != "extends" || e.Steps[0].Depth != 0 || e.Steps[1].Depth != 1 {
		t.Fatalf("steps %+v", e.Steps)
	}
	if got := e.Origins[0].Pos.String(); got != "templates/base.yml:3:9" {
		t.Errorf("origin %s", got)
	}
}

func TestExplainNilGraph(t *testing.T) {
	root, _ := threeFiles(t)
	e, err := Explain(root, nil, "build.image")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.Text(), "overrides   \"alpine\" (by extends at doc0:4:10)\n    written at  doc2:2:10\n    via") {
		t.Errorf("text:\n%s", e.Text())
	}
	if len(e.Origins[0].Includes) != 0 {
		t.Errorf("includes without a graph: %+v", e.Origins[0].Includes)
	}
}

func TestResolveForms(t *testing.T) {
	root, _ := threeFiles(t)
	for _, tc := range []struct{ in, want string }{
		{"build.image", "build.image"},
		{"build.script[0]", "build.script[0]"},
		{"build.script.0", "build.script[0]"},
		{"jobs:build:script", "build.script"},
		{"build:script", "build.script"},
		{"build:script:0", "build.script[0]"},
		{"/build/script/0", "build.script[0]"},
		{"/.go-template/image", `".go-template".image`},
		{".go-template.image", `".go-template".image`},
		{`".go-template".image`, `".go-template".image`},
		{".go-template:image", `".go-template".image`},
		{"stages", ""}, // see below: no stages: key, not found
		{"", ""},
	} {
		p, n, err := Resolve(root, tc.in)
		if tc.in == "stages" {
			if err == nil {
				t.Errorf("stages: found %s", p)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)
			continue
		}
		if p.Dotted() != tc.want || n == nil {
			t.Errorf("%q: got %q, want %q", tc.in, p.Dotted(), tc.want)
		}
	}
}

func TestResolveKeyWithSeparator(t *testing.T) {
	var reg = newRegistry()
	d := newDoc(t, reg, 1, "a.yml", "a.b:\n  c:d: 1\n")
	root := d.mapping(1, 1, "a.b", d.key(1, 1, "a.b"), d.mapping(2, 3, "c:d", d.key(2, 3, "c:d"), d.str(2, 8, "1")))
	for _, in := range []string{"a.b.c:d", `"a.b"."c:d"`, "a.b:c:d", "/a.b/c:d"} {
		p, _, err := Resolve(root, in)
		if err != nil || p.Dotted() != `"a.b".c:d` {
			t.Errorf("%q: %v %v", in, p, err)
		}
	}
}

func TestNotFound(t *testing.T) {
	root, _ := threeFiles(t)
	for _, tc := range []struct{ in, prefix, nearest, msg string }{
		{"build.imag", "build", "build.image",
			`path "build.imag" does not exist; nearest existing path: build.image (has image, tags, script, extends)`},
		{"jobs:build:imag", "build", "build.image", ""},
		{"build.imag.x", "build", "build.image", ""},
		{".go-templat.image", "", `".go-template".image`, ""},
		{"/build/script/5", "build.script", "build.script",
			`path "/build/script/5" does not exist; nearest existing path: build.script (has [0])`},
		{"build.image.x", "build.image", "build.image", ""},
		{"zzzzzz", "", "", ""},
	} {
		_, _, err := Resolve(root, tc.in)
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("%q: error %v", tc.in, err)
			continue
		}
		if nf.Prefix.Dotted() != tc.prefix || nf.Nearest.Dotted() != tc.nearest {
			t.Errorf("%q: prefix %q nearest %q", tc.in, nf.Prefix, nf.Nearest)
		}
		if tc.msg != "" && nf.Error() != tc.msg {
			t.Errorf("%q: message %s", tc.in, nf.Error())
		}
	}
	if _, _, err := Resolve(root, "build.script[x"); err == nil {
		t.Error("malformed path resolved")
	}
	if _, err := Explain(root, nil, "build.imag"); err == nil {
		t.Error("Explain of a missing path succeeded")
	}
}

func TestTraceThreeFile(t *testing.T) {
	root, g := threeFiles(t)
	tr, err := Trace(root, g, "build")
	if err != nil {
		t.Fatal(err)
	}
	want := `job build at .gitlab-ci.yml:2:1
own file .gitlab-ci.yml
  image = "golang:1.25"
    written at  .gitlab-ci.yml:4:10
    overrides   "alpine" (by extends at .gitlab-ci.yml:4:10)
      written at  templates/base.yml:2:10
      include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
      via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
      via         extends .go-template → .base-template (templates/language.yml:3:12)
  extends = ".go-template"
    written at  .gitlab-ci.yml:3:12
    overrides   ".base-template" (by extends at .gitlab-ci.yml:3:12)
      written at  templates/language.yml:3:12
      include     templates/language.yml ← .gitlab-ci.yml (include[0])
      via         extends build → .go-template (.gitlab-ci.yml:3:12)
extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
  tags[0] = "docker"
    written at  templates/base.yml:3:10
    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
    via         extends .go-template → .base-template (templates/language.yml:3:12)
  script[0] = "make"
    written at  templates/base.yml:4:12
    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
    via         extends .go-template → .base-template (templates/language.yml:3:12)
`
	if got := tr.Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
	if len(tr.Groups) != 2 || tr.Groups[0].Source != SourceOwn || tr.Groups[1].Source != SourceExtends || tr.Groups[1].Base != ".base-template" {
		t.Errorf("groups %+v", tr.Groups)
	}
	j, err := tr.JSON()
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "trace-build.json", j)
}

func TestTraceUnknownJob(t *testing.T) {
	root, g := threeFiles(t)
	_, err := Trace(root, g, "buidl")
	var nf *NotFoundError
	if !errors.As(err, &nf) || !nf.Job || err.Error() != `job "buidl" does not exist; did you mean build?` {
		t.Errorf("%v", err)
	}
	_, err = Trace(root, g, "nope")
	if err == nil || err.Error() != `job "nope" does not exist; top-level entries include build, .go-template, .base-template` {
		t.Errorf("%v", err)
	}
}

func TestReferenceAndInject(t *testing.T) {
	root, g := referenceFile(t)

	e, err := Explain(root, g, "test.script")
	if err != nil {
		t.Fatal(err)
	}
	if e.Steps[0].Op != "reference" || e.Steps[0].Target != `".setup".script` || e.Steps[0].Tag.String() != ".gitlab-ci.yml:4:11" {
		t.Errorf("steps %+v", e.Steps)
	}
	// An item of a referenced sequence keeps its own derivation; the
	// reference shows as an enclosing step.
	e, err = Explain(root, g, "test.script[0]")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Enclosing) != 1 || e.Enclosing[0].Of.Dotted() != "test.script" || e.Enclosing[0].Op != "reference" {
		t.Errorf("enclosing %+v", e.Enclosing)
	}
	if e.Origins[0].Pos.String() != ".gitlab-ci.yml:2:12" {
		t.Errorf("origin %+v", e.Origins[0])
	}

	e, err = Explain(root, g, "stages[0]")
	if err != nil {
		t.Fatal(err)
	}
	if o := e.Origins[0]; o.Op != "inject" || o.Pos != nil || o.Reason != "edge stage .pre" || o.Upstream == "" {
		t.Errorf("origin %+v", o)
	}

	tr, err := Trace(root, g, "test")
	if err != nil {
		t.Fatal(err)
	}
	want := `job test at .gitlab-ci.yml:3:1
own file .gitlab-ci.yml
  image = "ruby"
    written at  .gitlab-ci.yml:5:10
reference ".setup".script at .gitlab-ci.yml:4:11
  script[0] = "echo hi"
    within      test.script: !reference ".setup".script at .gitlab-ci.yml:4:11
    written at  .gitlab-ci.yml:2:12
`
	if got := tr.Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}

	// What does the !reference line affect? The referenced sequence and its
	// item, through the tag.
	u := WhereUsed(root, g, Target{Doc: 0, Line: 4})
	if got := u.Text(); got != `via test.script = ["echo hi"] (reference at .gitlab-ci.yml:4:11)
via test.script[0] = "echo hi" (reference at .gitlab-ci.yml:4:11)
` {
		t.Errorf("uses:\n%s", got)
	}
}

func TestWhereUsed(t *testing.T) {
	root, g := threeFiles(t)
	// templates/base.yml line 2, `image: alpine`: written there for the two
	// templates, and lost to build's own image.
	u := WhereUsed(root, g, Target{Doc: 2, Line: 2})
	want := `origin ".base-template".image = "alpine" (parse at templates/base.yml:2:10)
origin ".go-template".image = "alpine" (parse at templates/base.yml:2:10)
shadowed build.image = "golang:1.25" (parse at templates/base.yml:2:10)
`
	if got := u.Text(); got != want {
		t.Errorf("uses:\n%s\nwant:\n%s", got, want)
	}
	// A span: just the alpine token.
	sp := prov.SpanOf(prov.Pos{Doc: 2, Line: 2, Col: 10, Offset: 25}, prov.Pos{Doc: 2, Line: 2, Col: 16, Offset: 31})
	u = WhereUsed(root, g, Target{Span: sp})
	if len(u.Uses) != 3 || u.Uses[0].Path.Dotted() != `".base-template".image` {
		t.Errorf("span uses:\n%s", u.Text())
	}
	// The extends: line of language.yml carries every value build and
	// .go-template inherit.
	u = WhereUsed(root, g, Target{Doc: 1, Line: 3})
	var via []string
	for _, x := range u.Uses {
		if x.Role == RoleVia {
			via = append(via, x.Path.Dotted())
		}
	}
	if got := strings.Join(via, " "); got != `".go-template".image ".go-template".tags ".go-template".tags[0] ".go-template".script ".go-template".script[0] build.tags build.tags[0] build.script build.script[0]` {
		t.Errorf("via: %s", got)
	}
	j, err := u.JSON()
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "whereused-language-3.json", j)
}

// Two runs from scratch give the same bytes, for every output.
func TestDeterminism(t *testing.T) {
	render := func() []byte {
		var out bytes.Buffer
		root, g := threeFiles(t)
		for _, p := range []string{"build.image", "build.tags", "build", ".go-template.script[0]", ""} {
			e, err := Explain(root, g, p)
			if err != nil {
				t.Fatal(err)
			}
			j, _ := e.JSON()
			out.Write(j)
			out.WriteString(e.Text())
		}
		for _, job := range []string{"build", ".go-template", ".base-template"} {
			tr, err := Trace(root, g, job)
			if err != nil {
				t.Fatal(err)
			}
			j, _ := tr.JSON()
			out.Write(j)
			out.WriteString(tr.Text())
		}
		for doc := prov.DocID(0); doc < 3; doc++ {
			u := WhereUsed(root, g, Target{Doc: doc})
			j, _ := u.JSON()
			out.Write(j)
			out.WriteString(u.Text())
		}
		return out.Bytes()
	}
	first := render()
	for range 10 {
		if !bytes.Equal(render(), first) {
			t.Fatal("output differs between runs")
		}
	}
}

// Every JSON object always carries the same keys, whatever is absent.
func TestJSONFieldNames(t *testing.T) {
	root, g := referenceFile(t)
	e, err := Explain(root, g, "stages[0]")
	if err != nil {
		t.Fatal(err)
	}
	j, _ := e.JSON()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(j, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"path", "pointer", "kind", "value", "enclosing", "origins", "steps", "overrides"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing %q in %s", k, j)
		}
	}
	if string(m["steps"]) != "[]" || string(m["enclosing"]) != "[]" {
		t.Errorf("absent lists must be []: %s", j)
	}
}
