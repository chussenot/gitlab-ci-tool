package compat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

var testPin = Pin{Version: "19.7.0", Tag: "v19.7.0-ee", Edition: "ee"}

const header = "desc\narea: include\nfeatures: [include.local, extends]\nsource: hand-written\n"

func archive(extra string) string {
	return header + "-- .gitlab-ci.yml --\na: 1\n" + extra
}

func rec(body string) string {
	return "-- expected/gitlab-src@v19.7.0-ee.json --\n" + body + "\n"
}

func mustErr(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Fatalf("want error containing %q, got %v", sub, err)
	}
}

func TestTxtar(t *testing.T) {
	c, files, err := parseTxtar("comment\n-- a --\nx\n-- b/c --\n\ny")
	if err != nil || c != "comment\n" || len(files) != 2 || files[0].Data != "x\n" || files[1].Name != "b/c" || files[1].Data != "\ny" {
		t.Fatalf("got %q %v %v", c, files, err)
	}
	_, _, err = parseTxtar("-- a --\n-- a --\n")
	mustErr(t, err, "twice")
	if _, ok := marker("-- --"); ok {
		t.Fatal("empty name is not a marker")
	}
}

// A file is kept exactly as written: one without a final newline can only be the
// archive's last member, so the recorder writes expected/ just before it. Both
// orders read the same case.
func TestTxtarFinalNewline(t *testing.T) {
	arc := header + "-- case.yaml --\nmode: lint\n" + rec(okRec) + "-- .gitlab-ci.yml --\na: 1\n---"
	c, err := ParseCase(arc, testPin)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := c.File(".gitlab-ci.yml"); d != "a: 1\n---" || c.Expected == nil {
		t.Fatalf("got %q, expected %v", d, c.Expected)
	}
	// The committed case the convention exists for.
	pin, err := ParsePin(mustRead(t, "../../gitlab-pin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c, err = LoadCase("../../testdata/compat", "../../testdata/compat/yaml/div-13j-trailing-marker-no-newline.txtar", pin)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := c.File(".gitlab-ci.yml"); d != "a: 1\n---" || c.Expected == nil {
		t.Fatalf("got %q, expected %v", d, c.Expected)
	}
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMiniYAML(t *testing.T) {
	doc, err := parseDoc("a: x  # c\nb: [1, \"two, 2\", 'it''s']\nc: {k: v, \"q k\": \"w\"}\nd: {}\ne:\n  f: g\n  h: 1\n# only\n")
	if err != nil || len(doc) != 5 {
		t.Fatalf("%v %v", doc, err)
	}
	if doc[0].val.scalar != "x" || doc[1].val.list[1] != "two, 2" || doc[1].val.list[2] != "it's" ||
		doc[2].val.mapping["q k"] != "w" || len(doc[3].val.mapping) != 0 || doc[4].val.mapping["h"] != "1" {
		t.Fatalf("%+v", doc)
	}
	bad := map[string]string{
		"a: [1\n":              "unterminated",
		"a: 1\na: 2\n":         "duplicate",
		"  a: 1\n":             "unexpected indentation",
		"a: &x 1\n":            "unsupported",
		"a: [[1]]\n":           "nested",
		"a:\n\tb: 1\n":         "tab",
		"just text\n":          "key: value",
		"a: {b: [1]}\n":        "nested",
		"a: \"x\n":             "unterminated",
		"a: [1,,2]\n":          "empty element",
		"a:\n  b: 1\n  b: 2\n": "duplicate",
	}
	for in, want := range bad {
		if _, err := parseDoc(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want %q, got %v", in, want, err)
		}
	}
}

func TestParsePin(t *testing.T) {
	p, err := ParsePin("version: \"19.7.0\"\ntag: v19.7.0-ee\ncommit: abc\nedition: ee\nruby: \"3.3 3.4\"\n")
	if err != nil || p.ExpectedName() != "expected/gitlab-src@v19.7.0-ee.json" || strings.Join(p.Rubies, ",") != "3.3,3.4" ||
		p.VariantName("3.4") != "expected/gitlab-src@v19.7.0-ee+ruby-3.4.json" {
		t.Fatalf("%+v %v", p, err)
	}
	_, err = ParsePin("version: 1\nedition: xx\n")
	mustErr(t, err, "needs version")
	_, err = ParsePin("version: 1\nedition: ce\nfoo: 1\n")
	mustErr(t, err, "unknown key")
}

// A recording's merged value is as deep as GitLab lets a config be: max_yaml_depth
// (100 by default) is a setting. The reader's only cap is encoding/json's 10000
// levels; the oracle's Psych overflows its stack before 1500, so no recording can
// come near it.
func TestValueParseDeep(t *testing.T) {
	const depth = 9000
	v, err := ParseValue([]byte(`{"a":` + strings.Repeat("[", depth) + strings.Repeat("]", depth) + "}"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for cur, _ := v.Get("a"); cur.Kind == Array; n++ {
		if len(cur.Items) == 0 {
			n++
			break
		}
		cur = cur.Items[0]
	}
	if n != depth {
		t.Fatalf("depth %d, want %d", n, depth)
	}
}

func TestValueParseAndTags(t *testing.T) {
	v, err := ParseValue([]byte(`{"b":1,"a":{"$sym":"x"},"c":{"$float":"nan"},"d":{"$bytes":"AAE="},"e":{"$bigint":"123456789012345678901"},"f":[null,true,1.5],"$other":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if v.Members[0].Key != "b" || v.Members[1].Key != "a" {
		t.Fatal("key order lost")
	}
	kinds := []Kind{Number, Sym, Float, Bytes, BigInt, Array, Number}
	for i, k := range kinds {
		if v.Members[i].Value.Kind != k {
			t.Errorf("member %d: kind %v want %v", i, v.Members[i].Value.Kind, k)
		}
	}
	bad := map[string]string{
		`{"$sym":1}`:        "must carry a string",
		`{"$float":"huge"}`: "inf, -inf or nan",
		`{"$bytes":"@@"}`:   "not base64",
		`{"$bigint":"1.5"}`: "decimal digits",
		`{"a":1,"a":2}`:     "duplicate",
		`{"a":1} x`:         "trailing",
		`{"a":`:             "json",
	}
	for in, want := range bad {
		if _, err := ParseValue([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", in, want, err)
		}
	}
	// A tag with extra keys is an ordinary object.
	if o, err := ParseValue([]byte(`{"$sym":"x","y":1}`)); err != nil || o.Kind != Object {
		t.Fatalf("%v %v", o, err)
	}
}

func TestDiff(t *testing.T) {
	p := func(s string) Value {
		v, err := ParseValue([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct{ want, got, msg string }{
		{`{"a":[1,{"b":"x"}]}`, `{"a":[1,{"b":"x"}]}`, ""},
		// Integer 1 and Float 1.0 are different Ruby values (M1).
		{`1`, `1.0`, `$: want 1, got 1.0`},
		{`[100]`, `[1e2]`, `$[0]: want 100, got 1e2`},
		{`1.0`, `1.00`, ""},
		{`1.0e+20`, `1e20`, ""},
		{`1.5`, `1.25`, `want 1.5, got 1.25`},
		{`12345678901234567890`, `12345678901234567891`, `want 12345678901234567890`},
		{`{"a":[1,{"b":"x"}]}`, `{"a":[1,{"b":"y"}]}`, `$.a[1].b: want "x", got "y"`},
		{`{"a":1,"b":2}`, `{"b":2,"a":1}`, `key order differs at position 0: want "a", got "b"`},
		{`{"a":1}`, `{}`, `missing key "a"`},
		{`{"a":1}`, `{"a":1,"z":2}`, `unexpected key "z"`},
		{`[1,2]`, `[1]`, `want 2 elements, got 1`},
		{`{"a":{"$sym":"s"}}`, `{"a":"s"}`, `$.a: want :s, got "s"`},
		{`{"a b":null}`, `{"a b":false}`, `$["a b"]: want null, got false`},
		{`{"$float":"inf"}`, `{"$float":"nan"}`, `want float(inf), got float(nan)`},
	}
	for _, c := range cases {
		d := Diff(p(c.want), p(c.got))
		if c.msg == "" && d != "" || !strings.Contains(d, c.msg) {
			t.Errorf("%s vs %s: %q, want %q", c.want, c.got, d, c.msg)
		}
	}
	if !p(`{"a":1}`).Equal(NewObject(Member{"a", NewNumber("1")})) {
		t.Fatal("constructors differ from parsed")
	}
}

func TestParseCaseOK(t *testing.T) {
	arc := header + "-- case.yaml --\nentry: root.yml\nmode: lint\nsettings: {x: 1}\nfeature_flags: {f: true}\nvariables:\n  V: \"a b\"\n" +
		"-- root.yml --\nx: 1\n-- sub/a.yml --\ny: 2\n-- external.yaml --\nchanges: [a]\n" +
		"-- expected/gitlab-src@v19.6.0-ee.json --\nnot json, another version\n" +
		rec(`{"stamp":{"gitlab_version":"19.7.0","edition":"ee"},"valid":false,"errors":["e1"],"warnings":["w"],"yaml_error":null,"merged":null,"merged_yaml":null,"stages":null,"jobs":null,"includes":null}`)
	c, err := ParseCase(arc, testPin)
	if err != nil {
		t.Fatal(err)
	}
	if c.Entry != "root.yml" || c.Mode != "lint" || c.Settings["x"] != "1" || c.FeatureFlags["f"] != "true" || c.Variables["V"] != "a b" ||
		len(c.Files) != 2 || c.External != "changes: [a]\n" || c.Area != "include" || len(c.Features) != 2 || c.Description != "desc" {
		t.Fatalf("%+v", c)
	}
	if d, ok := c.File("sub/a.yml"); !ok || d != "y: 2\n" {
		t.Fatal("file lost")
	}
	if c.Expected == nil || c.Expected.Valid || c.Expected.Errors[0] != "e1" || c.Expected.Stages.Kind != Null || c.Expected.Merged.Kind != Null ||
		strings.Join(c.Expected.Recorded.Names(), ",") != "valid,errors,warnings,yaml_error,merged,stages,jobs,includes" {
		t.Fatalf("%+v", c.Expected)
	}
	d, err := ParseCase(archive(""), testPin)
	if err != nil || d.Expected != nil || d.Entry != ".gitlab-ci.yml" || d.Mode != "pipeline" {
		t.Fatalf("defaults: %+v %v", d, err)
	}
}

func TestParseCaseErrors(t *testing.T) {
	cases := map[string]string{
		"no description":    "\narea: a\n",
		"description first": "area: a\nfeatures: [x]\nsource: hand-written\n",
		"missing area":      "d\nfeatures: [x]\nsource: hand-written\n",
		"missing features":  "d\narea: a\nsource: hand-written\n",
		"missing source":    "d\narea: a\nfeatures: [x]\n",
		"unknown header":    header + "extra: 1\n",
		"bad source":        "d\narea: a\nfeatures: [x]\nsource: somewhere\n",
		"bad feature id":    "d\narea: a\nfeatures: [Bad Id]\nsource: hand-written\n",
		"duplicate feature": "d\narea: a\nfeatures: [x, x]\nsource: hand-written\n",
		"features scalar":   "d\narea: a\nfeatures: x\nsource: hand-written\n",
		"case.yaml key":     archive("-- case.yaml --\nentyr: x\n"),
		"case.yaml mode":    archive("-- case.yaml --\nmode: simulate\n"),
		"case.yaml map":     archive("-- case.yaml --\nsettings: x\n"),
		"unclean path":      archive("-- ../x.yml --\n1\n"),
		"recording junk":    archive(rec("{")),
		"recording field":   archive(rec(`{"stamp":{},"valid":true,"errors":[],"warnings":[],"bogus":1}`)),
		"recording missing": archive(rec(`{"stamp":{},"valid":true,"errors":[]}`)),
		"recording stamp":   archive(rec(`{"stamp":{"gitlab_version":"19.6.0"},"valid":true,"errors":[],"warnings":[]}`)),
		"recording types":   archive(rec(`{"stamp":{},"valid":"yes","errors":[],"warnings":[]}`)),
		"errors types":      archive(rec(`{"stamp":{},"valid":true,"errors":[1],"warnings":[]}`)),
		"yaml_error line":   archive(rec(`{"stamp":{},"valid":true,"errors":[],"warnings":[],"yaml_error":{"column":1}}`)),
		"yaml_error key":    archive(rec(`{"stamp":{},"valid":true,"errors":[],"warnings":[],"yaml_error":{"line":1,"x":1}}`)),
		"jobs type":         archive(rec(`{"stamp":{},"valid":true,"errors":[],"warnings":[],"jobs":{}}`)),
		"yaml_error column": archive(rec(`{"stamp":{},"valid":true,"errors":[],"warnings":[],"yaml_error":{"line":1}}`)),
		// M4: the entry file must be in the archive.
		"no entry file":   header + "-- other.yml --\na: 1\n",
		"no custom entry": archive("-- case.yaml --\nentry: root.yml\n"),
	}
	for name, arc := range cases {
		if _, err := ParseCase(arc, testPin); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// A recording stamped with another commit or another Ruby than the pin's is
// refused, like one for another version.
func TestParseCaseStampCommitAndRuby(t *testing.T) {
	pin := testPin
	pin.Commit, pin.Rubies = "abc123", []string{"3.3.14", "3.4.13"}
	stamped := func(commit, ruby string) string {
		return archive(rec(`{"stamp":{"gitlab_version":"19.7.0","edition":"ee","gitlab_commit":"` + commit + `","ruby":"` + ruby + `"},"valid":true,"errors":[],"warnings":[]}`))
	}
	if _, err := ParseCase(stamped("abc123", "3.3.14"), pin); err != nil {
		t.Errorf("matching stamp: %v", err)
	}
	if _, err := ParseCase(stamped("def456", "3.3.14"), pin); err == nil || !strings.Contains(err.Error(), "stamp.gitlab_commit") {
		t.Errorf("other commit: err = %v", err)
	}
	// The default recording is the default Ruby's.
	for _, ruby := range []string{"3.3.6", "3.4.13"} {
		if _, err := ParseCase(stamped("abc123", ruby), pin); err == nil || !strings.Contains(err.Error(), "stamp.ruby") {
			t.Errorf("ruby %s: err = %v", ruby, err)
		}
	}
}

// A case carries a second recording for a Ruby whose answer differs
// (ADR-0011); replayed under that Ruby, the case is compared with it.
func TestParseCaseRubyVariant(t *testing.T) {
	pin := testPin
	pin.Rubies = []string{"3.3.14", "3.4.13"}
	body := func(ruby, msg string) string {
		return `{"stamp":{"ruby":"` + ruby + `"},"valid":false,"errors":["` + msg + `"],"warnings":[]}`
	}
	variant := "-- " + pin.VariantName("3.4.13") + " --\n" + body("3.4.13", "b") + "\n"
	c, err := ParseCase(archive(rec(body("3.3.14", "a"))+variant), pin)
	if err != nil {
		t.Fatal(err)
	}
	if c.Expected.Errors[0] != "a" || c.ForRuby("3.4.13").Expected.Errors[0] != "b" || c.ForRuby("3.4.13").Ruby != "3.4.13" {
		t.Errorf("default %v, variant %v", c.Expected.Errors, c.ForRuby("3.4.13").Expected.Errors)
	}
	d, err := ParseCase(archive(rec(body("3.3.14", "a"))), pin)
	if err != nil || d.ForRuby("3.4.13").Expected != d.Expected {
		t.Errorf("no variant: %v", err)
	}
	if _, err := ParseCase(archive(variant), pin); err == nil || !strings.Contains(err.Error(), "without") {
		t.Errorf("variant alone: %v", err)
	}
	wrong := "-- " + pin.VariantName("3.4.13") + " --\n" + body("3.3.14", "b") + "\n"
	if _, err := ParseCase(archive(rec(body("3.3.14", "a"))+wrong), pin); err == nil || !strings.Contains(err.Error(), "stamp.ruby") {
		t.Errorf("variant stamped 3.3.14: %v", err)
	}
	if _, err := ParseCase(header+"-- case.yaml --\nsettings:\n  ruby: 3.4.13\n-- .gitlab-ci.yml --\na: 1\n", pin); err == nil ||
		!strings.Contains(err.Error(), "not a case setting") {
		t.Errorf("settings ruby: %v", err)
	}
}

func obsFull(e *Expected) Observed {
	return Observed{
		Implemented: FieldValid | FieldErrors | FieldWarnings | FieldYAMLError | FieldMerged | FieldStages | FieldJobs | FieldIncludes,
		Valid:       e.Valid, Errors: e.Errors, Warnings: e.Warnings, YAMLError: e.YAMLError,
		Merged: e.Merged, Stages: e.Stages, Jobs: e.Jobs, Includes: e.Includes,
	}
}

func TestCompare(t *testing.T) {
	merged := NewObject(Member{"a", NewNumber("1")}, Member{"b", NewNumber("2")})
	exp := &Expected{Valid: true, Errors: []string{"e1", "e2"}, Warnings: []string{"w"}, Merged: merged,
		Stages: NewArray(NewString("test")), Jobs: NewArray(NewString("j")), Includes: NewArray()}
	if o := Compare(exp, obsFull(exp)); len(o.Mismatches) != 0 || o.Compared == 0 {
		t.Fatalf("%+v", o)
	}
	mut := map[string]func(*Observed){
		"valid: want true, got false":         func(o *Observed) { o.Valid = false },
		"errors[1]: want \"e2\"":              func(o *Observed) { o.Errors = []string{"e1", "x"} },
		"errors: want 2 entries":              func(o *Observed) { o.Errors = []string{"e1"} },
		"errors[0]":                           func(o *Observed) { o.Errors = []string{"e2", "e1"} }, // order matters
		"warnings: want 1":                    func(o *Observed) { o.Warnings = nil },
		"merged $: key order differs":         func(o *Observed) { o.Merged = NewObject(merged.Members[1], merged.Members[0]) },
		"stages $: want [\"test\"], got null": func(o *Observed) { o.Stages = Value{} },
		"jobs $[0]":                           func(o *Observed) { o.Jobs = NewArray(NewString("k")) },
		"includes $: want 0":                  func(o *Observed) { o.Includes = NewArray(Value{}) },
		"yaml_error: want none":               func(o *Observed) { o.YAMLError = &YAMLError{Line: 3} },
	}
	for want, f := range mut {
		o := obsFull(exp)
		f(&o)
		out := Compare(exp, o)
		if len(out.Mismatches) != 1 || !strings.Contains(out.Mismatches[0], want) {
			t.Errorf("want %q, got %v", want, out.Mismatches)
		}
	}
	// Only implemented fields are compared.
	out := Compare(exp, Observed{Implemented: FieldValid, Valid: true, Errors: []string{"garbage"}})
	if out.Compared != FieldValid || len(out.Mismatches) != 0 {
		t.Fatalf("%+v", out)
	}
	if out := Compare(exp, Observed{}); out.Compared != 0 {
		t.Fatal("nothing implemented must compare nothing")
	}
}

func TestCompareYAMLError(t *testing.T) {
	exp := &Expected{Errors: []string{"libyaml wording"}, YAMLError: &YAMLError{Line: 2, Column: 4}}
	both := FieldErrors | FieldYAMLError
	ok := Observed{Implemented: both, Errors: []string{"libyaml wording"}, YAMLError: &YAMLError{Line: 2, Column: 4, Problem: "x"}}
	if o := Compare(exp, ok); len(o.Mismatches) != 0 || o.Compared != both {
		t.Fatalf("both fields count as compared: %+v", o)
	}
	// M2: exactly one error, of the syntax-error category, at the recorded
	// line and column, with the recorded text.
	muts := map[string]func(*Observed){
		`want "libyaml wording", got "other wording"`: func(o *Observed) { o.Errors = []string{"other wording"} },
		"want line 2 column 4, got line 5 column 4":   func(o *Observed) { o.YAMLError = &YAMLError{Line: 5, Column: 4} },
		"want line 2 column 4, got line 2 column 1":   func(o *Observed) { o.YAMLError = &YAMLError{Line: 2, Column: 1} },
		"got another kind of error: \"Local file":     func(o *Observed) { o.YAMLError, o.Errors = nil, []string{"Local file `x` does not exist!"} },
		"got no error": func(o *Observed) { o.YAMLError, o.Errors = nil, nil },
		"want exactly one error": func(o *Observed) {
			o.Errors = []string{"syntax", "jobs config should contain at least one visible job"}
		},
		"want exactly one error, the syn": func(o *Observed) { o.Errors = nil },
	}
	for want, f := range muts {
		o := ok
		f(&o)
		if out := Compare(exp, o); len(out.Mismatches) != 1 || !strings.Contains(out.Mismatches[0], want) {
			t.Errorf("%s: %v", want, out.Mismatches)
		}
	}
	// The policy reads both fields: either alone compares nothing.
	for _, f := range []Fields{FieldErrors, FieldYAMLError} {
		if o := Compare(exp, Observed{Implemented: f, Errors: []string{"x"}}); o.Compared != 0 || len(o.Mismatches) != 0 {
			t.Fatalf("%v alone: %+v", f.Names(), o)
		}
	}
	// No recorded syntax error: one reported is a mismatch.
	none := &Expected{Errors: []string{"e"}}
	if o := Compare(none, Observed{Implemented: both, Errors: []string{"e"}, YAMLError: &YAMLError{Line: 3}}); len(o.Mismatches) != 1 || !strings.Contains(o.Mismatches[0], "want none") {
		t.Fatalf("%+v", o)
	}
}

// M3: the engine's own output goes through the oracle's address
// normalisation before it is compared.
func TestCompareNormalisesAddresses(t *testing.T) {
	const rec = "#<Gitlab::Ci::Config::Yaml::Tags::Reference:0xXXXXXXXX>"
	const raw = "#<Gitlab::Ci::Config::Yaml::Tags::Reference:0x00007f66d6274a68>"
	low := "jobs #<gitlab::ci::config::yaml::tags::reference:0xXXXXXXXX> config contains unknown keys"
	exp := &Expected{Valid: false, Errors: []string{low}, Warnings: []string{rec},
		Merged: NewObject(Member{rec, NewArray(NewString("x " + rec))}), Stages: NewArray(NewString(rec)),
		Jobs: NewArray(NewString(rec)), Includes: NewArray(NewObject(Member{"raw", NewString(rec)}))}
	obs := Observed{Implemented: FieldValid | FieldErrors | FieldWarnings | FieldYAMLError | FieldMerged | FieldStages | FieldJobs | FieldIncludes,
		Errors:   []string{strings.ReplaceAll(low, "0xXXXXXXXX", "0x00007f66d6274a68")},
		Warnings: []string{raw}, Merged: NewObject(Member{raw, NewArray(NewString("x " + raw))}), Stages: NewArray(NewString(raw)),
		Jobs: NewArray(NewString(raw)), Includes: NewArray(NewObject(Member{"raw", NewString(raw)}))}
	if o := Compare(exp, obs); len(o.Mismatches) != 0 {
		t.Fatalf("%v", o.Mismatches)
	}
	if obs.Warnings[0] != raw || obs.Merged.Members[0].Key != raw {
		t.Fatal("the engine's values must not be modified")
	}
	for in, want := range map[string]string{
		"0x00007f66d6274a68 #<x":    "0x00007f66d6274a68 #<x",
		"#<A::B:0x1> and #<C:0xff>": "#<A::B:0xXXXXXXXX> and #<C:0xXXXXXXXX>",
		"#<1A:0x1>":                 "#<1A:0x1>",
	} {
		if got := normalizeAddresses(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

type fnEngine func(*Case) Observed

func (f fnEngine) Run(c *Case) Observed { return f(c) }

func writeTree(t *testing.T, files map[string]string) Options {
	t.Helper()
	dir := t.TempDir()
	files["gitlab-pin.yaml"] = "version: \"19.7.0\"\nedition: ee\n"
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(dir, "cases")
	return Options{Root: root, PinFile: filepath.Join(dir, "gitlab-pin.yaml"),
		KnownDifferencesFile: filepath.Join(root, "known-differences.yaml"), ResultsFile: filepath.Join(dir, "out", "results.json")}
}

const okRec = `{"stamp":{},"valid":true,"errors":[],"warnings":[]}`
const kdEntry = "- case: a.txtar\n  id: kd-1\n  reason: because: yes\n  feature: include.local\n"

func statusOf(t *testing.T, o Options, e Engine) (*Report, map[string]CaseResult) {
	t.Helper()
	rep, err := Run(o, e)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]CaseResult{}
	for _, c := range rep.Cases {
		m[c.Case] = c
	}
	return rep, m
}

var (
	// okRec records valid, errors and warnings: an engine must claim all
	// three to pass it.
	okFields   = FieldValid | FieldErrors | FieldWarnings
	passEngine = fnEngine(func(*Case) Observed { return Observed{Implemented: okFields, Valid: true} })
	failEngine = fnEngine(func(*Case) Observed { return Observed{Implemented: okFields, Valid: false} })
)

func TestRunStatuses(t *testing.T) {
	o := writeTree(t, map[string]string{
		"cases/a.txtar":                archive(rec(okRec)),
		"cases/sub/b.txtar":            archive(""),
		"cases/sub/bad.txtar":          "no headers\n",
		"cases/known-differences.yaml": "[]\n",
	})
	rep, m := statusOf(t, o, passEngine)
	if m["a.txtar"].Status != StatusPass || m["sub/b.txtar"].Status != StatusUnrecorded || m["sub/bad.txtar"].Status != StatusFail {
		t.Fatalf("%+v", m)
	}
	if v := m["a.txtar"].Valid; v == nil || !*v {
		t.Fatal("recorded validity must be reported")
	}
	if len(rep.Problems) != 0 {
		t.Fatal(rep.Problems)
	}
	_, m = statusOf(t, o, failEngine)
	if m["a.txtar"].Status != StatusFail || !strings.Contains(m["a.txtar"].Detail, "valid: want true, got false") {
		t.Fatalf("%+v", m["a.txtar"])
	}
	_, m = statusOf(t, o, StubEngine{})
	if m["a.txtar"].Status != StatusNotImplemented {
		t.Fatalf("%+v", m["a.txtar"])
	}
	// Implementing nothing comparable is not-implemented too.
	_, m = statusOf(t, o, fnEngine(func(*Case) Observed { return Observed{} }))
	if m["a.txtar"].Status != StatusNotImplemented || m["a.txtar"].NotCompared != nil {
		t.Fatalf("%+v", m["a.txtar"])
	}
}

// H1: matching compared fields are not a pass while the recording holds a
// field the engine does not implement, a recorded null included; stages and
// jobs (O3) included: no case passes at O2.
func TestRunPartialIsNotImplemented(t *testing.T) {
	full := `{"stamp":{},"valid":false,"errors":["e"],"warnings":[],"yaml_error":null,"merged":{"a":1},"merged_yaml":"a: 1\n","stages":null,"jobs":null,"includes":[]}`
	o := writeTree(t, map[string]string{"cases/a.txtar": archive(rec(full))})
	slice1 := FieldValid | FieldErrors | FieldWarnings | FieldYAMLError | FieldMerged | FieldIncludes
	engine := func(f Fields, valid bool) Engine {
		return fnEngine(func(*Case) Observed {
			return Observed{Implemented: f, Valid: valid, Errors: []string{"e"}, Warnings: []string{},
				Merged: NewObject(Member{"a", NewNumber("1")}), Includes: NewArray()}
		})
	}
	_, m := statusOf(t, o, engine(slice1, false))
	if r := m["a.txtar"]; r.Status != StatusNotImplemented || strings.Join(r.NotCompared, ",") != "stages,jobs" {
		t.Fatalf("recorded null stages and jobs, not claimed: %+v", r)
	}
	_, m = statusOf(t, o, engine(slice1&^FieldWarnings, false))
	if r := m["a.txtar"]; r.Status != StatusNotImplemented || strings.Join(r.NotCompared, ",") != "warnings,stages,jobs" {
		t.Fatalf("warnings not claimed: %+v", r)
	}
	// Claiming them (the null for an invalid result) completes the case.
	_, m = statusOf(t, o, engine(slice1|FieldStages|FieldJobs, false))
	if r := m["a.txtar"]; r.Status != StatusPass || r.NotCompared != nil {
		t.Fatalf("%+v", r)
	}
	// A compared mismatch fails, whatever is left uncompared.
	_, m = statusOf(t, o, engine(FieldValid, true))
	if r := m["a.txtar"]; r.Status != StatusFail || r.NotCompared != nil {
		t.Fatalf("%+v", r)
	}
	// One recorded field short is enough.
	_, m = statusOf(t, o, engine((slice1|FieldStages|FieldJobs)&^FieldWarnings, false))
	if r := m["a.txtar"]; r.Status != StatusNotImplemented {
		t.Fatalf("%+v", r)
	}
}

func TestRunKnownDifferences(t *testing.T) {
	tree := func(kd string) Options {
		return writeTree(t, map[string]string{"cases/a.txtar": archive(rec(okRec)), "cases/known-differences.yaml": kd})
	}
	// Listed and mismatching: tolerated.
	_, m := statusOf(t, tree(kdEntry), failEngine)
	if m["a.txtar"].Status != StatusKnownDifference || m["a.txtar"].KnownDifference != "kd-1" {
		t.Fatalf("%+v", m["a.txtar"])
	}
	// Listed but passing: fails.
	_, m = statusOf(t, tree(kdEntry), passEngine)
	if m["a.txtar"].Status != StatusFail || !strings.Contains(m["a.txtar"].Detail, "passes") {
		t.Fatalf("%+v", m["a.txtar"])
	}
	// L4: listed but not implemented (unsupported, nothing claimed, or a
	// recorded field not claimed): nothing to tolerate, the entry fails.
	partial := fnEngine(func(*Case) Observed { return Observed{Implemented: FieldValid, Valid: true} })
	for name, e := range map[string]Engine{"stub": StubEngine{}, "nothing claimed": fnEngine(func(*Case) Observed { return Observed{} }), "partial": partial} {
		_, m = statusOf(t, tree(kdEntry), e)
		if m["a.txtar"].Status != StatusFail || !strings.Contains(m["a.txtar"].Detail, "remove the entry") {
			t.Errorf("%s: %+v", name, m["a.txtar"])
		}
	}
	// Listed but unrecorded: fails too.
	o := writeTree(t, map[string]string{"cases/a.txtar": archive(""), "cases/known-differences.yaml": kdEntry})
	if _, m = statusOf(t, o, failEngine); m["a.txtar"].Status != StatusFail {
		t.Errorf("unrecorded: %+v", m["a.txtar"])
	}
	// Unlisted mismatch fails (covered above). A feature the case lacks fails.
	_, m = statusOf(t, tree(strings.Replace(kdEntry, "include.local", "extends.x", 1)), failEngine)
	if m["a.txtar"].Status != StatusFail || !strings.Contains(m["a.txtar"].Detail, "does not declare") {
		t.Fatalf("%+v", m["a.txtar"])
	}
	// An entry for a missing case is a problem.
	rep, _ := statusOf(t, tree(strings.Replace(kdEntry, "a.txtar", "gone.txtar", 1)), failEngine)
	if len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "does not exist") {
		t.Fatal(rep.Problems)
	}
	// A malformed file is a problem.
	rep, _ = statusOf(t, tree("- case: x\n"), failEngine)
	if len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "known-differences.yaml") {
		t.Fatal(rep.Problems)
	}
}

func TestParseKnownDifferences(t *testing.T) {
	if k, err := ParseKnownDifferences("# c\n[]\n"); err != nil || len(k) != 0 {
		t.Fatal(k, err)
	}
	k, err := ParseKnownDifferences(kdEntry + "- case: b.txtar\n  id: kd-2\n  reason: \"q\"\n  feature: f\n")
	if err != nil || len(k) != 2 || k[0].Reason != "because: yes" || k[1].Reason != "q" {
		t.Fatal(k, err)
	}
	bad := map[string]string{
		"- case: a\n  id: x\n  reason: r\n":                           "no \"feature\"",
		"- case: a\n  id: x\n  reason: r\n  feature: f\n  extra: 1\n": "unknown key",
		"  case: a\n":            "expected",
		"- case: a\n  case: b\n": "duplicate key",
		kdEntry + strings.Replace(kdEntry, "a.txtar", "b.txtar", 1): "duplicate known difference id",
		kdEntry + strings.Replace(kdEntry, "kd-1", "kd-9", 1):       "listed twice",
	}
	for in, want := range bad {
		if _, err := ParseKnownDifferences(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want %q, got %v", in, want, err)
		}
	}
}

func TestResultsFile(t *testing.T) {
	o := writeTree(t, map[string]string{"cases/a.txtar": archive(rec(okRec))})
	rep, _ := statusOf(t, o, passEngine)
	if err := rep.WriteResults(o.ResultsFile); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(o.ResultsFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"case": "a.txtar"`, `"status": "pass"`, `"include.local"`, `"valid": true`, `"area": "include"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("results lack %s:\n%s", want, data)
		}
	}
}

func TestRunNoCasesNeedsNoPin(t *testing.T) {
	rep, err := Run(Options{Root: filepath.Join(t.TempDir(), "none"), PinFile: "/nonexistent"}, StubEngine{})
	if err != nil || len(rep.Cases) != 0 {
		t.Fatal(rep, err)
	}
	// With a case, a missing pin stops the replay.
	o := writeTree(t, map[string]string{"cases/a.txtar": archive("")})
	o.PinFile = "/nonexistent"
	if _, err := Run(o, StubEngine{}); err == nil {
		t.Fatal("want an error without the pin")
	}
}

func TestOwnTestdata(t *testing.T) {
	pin := testPin
	rep, err := Run(Options{Root: "testdata", PinFile: "../../gitlab-pin.yaml", KnownDifferencesFile: "testdata/none.yaml"}, StubEngine{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Pin.Version != pin.Version {
		t.Skipf("pin moved to %s; the testdata recordings are for %s", rep.Pin.Version, pin.Version)
	}
	if len(rep.Cases) != 2 {
		t.Fatalf("%+v", rep.Cases)
	}
	for _, c := range rep.Cases {
		if c.Status != StatusNotImplemented {
			t.Errorf("%+v", c)
		}
	}
	// A perfect engine replays both cases: the mixed valid/invalid pair.
	c, err := LoadCase("testdata", "testdata/invalid.txtar", pin)
	if err != nil {
		t.Fatal(err)
	}
	r := replay(c, fnEngine(func(c *Case) Observed {
		o := obsFull(c.Expected)
		return o
	}), KnownDifference{})
	if r.Status != StatusPass || c.Path != "invalid.txtar" {
		t.Fatalf("%+v", r)
	}
}

func TestCompareMaskedPaths(t *testing.T) {
	job := func(reports, script string) Value {
		return NewObject(Member{"script", NewString(script)},
			Member{"artifacts", NewObject(Member{"reports", NewString(reports)}, Member{"name", NewString("n")})})
	}
	merged := func(reports, script string) Value {
		return NewObject(Member{"stages", NewArray(NewString("test"))}, Member{"j", job(reports, script)})
	}
	exp := &Expected{Merged: merged("a", "x")}
	run := func(got Value) []string {
		return Compare(exp, Observed{Implemented: FieldMerged, Merged: got, MaskedPaths: []prov.Path{prov.KeyPath("j", "artifacts", "reports")}}).Mismatches
	}
	if m := run(merged("b", "x")); len(m) != 0 {
		t.Errorf("difference under a masked path must not fail: %v", m)
	}
	if m := run(merged("a", "y")); len(m) != 1 {
		t.Errorf("unrelated difference must fail: %v", m)
	}
	swapped := NewObject(Member{"j", job("a", "x")}, Member{"stages", NewArray(NewString("test"))})
	if m := run(swapped); len(m) != 1 {
		t.Errorf("key order outside the mask must still be compared: %v", m)
	}
	if m := Compare(exp, Observed{Implemented: FieldMerged, Merged: merged("b", "x")}).Mismatches; len(m) != 1 {
		t.Errorf("no mask: %v", m)
	}
}

// composed (O2) is a recorded field: read, compared when claimed, and until then it
// leaves the case not-implemented.
func TestRunComposedIsRecordedNotCompared(t *testing.T) {
	full := `{"stamp":{},"valid":true,"errors":[],"warnings":[],"yaml_error":null,"merged":{"a":1},"stages":["test"],"jobs":[],"composed":{"stages":["test"],"jobs":{}},"includes":[]}`
	o := writeTree(t, map[string]string{"cases/a.txtar": archive(rec(full))})
	all := FieldValid | FieldErrors | FieldWarnings | FieldYAMLError | FieldMerged | FieldStages | FieldJobs | FieldIncludes
	engine := func(f Fields, composed Value) Engine {
		return fnEngine(func(*Case) Observed {
			return Observed{Implemented: f, Valid: true, Errors: []string{}, Warnings: []string{}, Stages: NewArray(NewString("test")),
				Merged: NewObject(Member{"a", NewNumber("1")}), Jobs: NewArray(), Includes: NewArray(), Composed: composed}
		})
	}
	want := NewObject(Member{"stages", NewArray(NewString("test"))}, Member{"jobs", NewObject()})
	_, m := statusOf(t, o, engine(all, Value{}))
	if r := m["a.txtar"]; r.Status != StatusNotImplemented || strings.Join(r.NotCompared, ",") != "composed" {
		t.Fatalf("%+v", r)
	}
	_, m = statusOf(t, o, engine(all|FieldComposed, want))
	if r := m["a.txtar"]; r.Status != StatusPass {
		t.Fatalf("%+v", r)
	}
	_, m = statusOf(t, o, engine(all|FieldComposed, NewObject()))
	if r := m["a.txtar"]; r.Status != StatusFail {
		t.Fatalf("%+v", r)
	}
}

// A case must declare every feature the engine reports as not checked
// (openspec entry-parity, "A case declares the features that block it").
func TestRunBlockedFeatureMustBeDeclared(t *testing.T) {
	o := writeTree(t, map[string]string{"cases/a.txtar": archive(rec(okRec)), "cases/known-differences.yaml": "[]\n"})
	blocked := func(fs ...string) Engine {
		return fnEngine(func(*Case) Observed { return Observed{Unsupported: true, Blocked: fs} })
	}
	_, m := statusOf(t, o, blocked("keyword.schema"))
	if m["a.txtar"].Status != StatusFail || !strings.Contains(m["a.txtar"].Detail, `"keyword.schema"`) {
		t.Fatalf("%+v", m["a.txtar"])
	}
	_, m = statusOf(t, o, blocked("extends"))
	if m["a.txtar"].Status != StatusNotImplemented {
		t.Fatalf("%+v", m["a.txtar"])
	}
}
