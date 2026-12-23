package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

// TestMain is also the oracle of these tests: with DIFFFUZZ_FAKE_ORACLE set, the
// test binary records a directory as tools/oracle/oracle does. A file that holds
// CRASH ends the process, REFUSE is refused, GITLAB
// too with a place in GitLab's code, a tab together with a quote is invalid.
func TestMain(m *testing.M) {
	if os.Getenv("DIFFFUZZ_FAKE_ORACLE") == "" {
		os.Exit(m.Run())
	}
	args := os.Args[len(os.Args)-3:]
	if args[0] != "record" || args[1] != "--this-ruby" {
		os.Exit(9)
	}
	paths, _ := filepath.Glob(filepath.Join(args[2], "*.txtar"))
	status := 0
	for _, p := range paths {
		data, _ := os.ReadFile(p)
		s := string(data)
		switch {
		case strings.Contains(s, "CRASH"):
			fmt.Println("stack level too deep (SystemStackError)")
			os.Exit(1)
		case strings.Contains(s, "REFUSE"):
			fmt.Printf("error     %s: TypeError: no\n", p)
			status = 1
			continue
		case strings.Contains(s, "GITLAB"):
			fmt.Printf("error     %s (lib/a.rb:12): TypeError: no\n", p)
			status = 1
			continue
		}
		result := `{"stamp": {}, "valid": true, "errors": [], "warnings": []}`
		if strings.Contains(s, "\t") && strings.Contains(s, `"`) {
			result = `{"stamp": {}, "valid": false, "errors": ["bad 12"], "warnings": []}`
		}
		comment, files, _ := compat.ParseArchive(s)
		files = slices.DeleteFunc(files, func(f compat.File) bool { return strings.HasPrefix(f.Name, "expected/") })
		files = slices.Insert(files, 0, compat.File{Name: testPin.ExpectedName(), Data: result + "\n"})
		_ = os.WriteFile(p, []byte(format(comment, files)), 0o644)
		fmt.Printf("recorded  valid      1 ms  %s\n", p)
	}
	os.Exit(status)
}

var testPin = compat.Pin{Version: "19.7.0", Edition: "ee"}

// acceptAll says every configuration is valid.
type acceptAll struct{}

func (acceptAll) Run(*compat.Case) compat.Observed {
	return compat.Observed{Implemented: compat.FieldValid | compat.FieldErrors | compat.FieldWarnings, Valid: true, Errors: []string{}, Warnings: []string{}}
}

func testFuzzer(t *testing.T) *fuzzer {
	t.Helper()
	t.Setenv("DIFFFUZZ_FAKE_ORACLE", "1")
	return &fuzzer{pin: testPin, engine: acceptAll{}, log: io.Discard,
		oracle: oracle{command: []string{os.Args[0]}, dir: filepath.Join(t.TempDir(), "work"), timeout: time.Minute}}
}

func archiveOf(entry string) string {
	return "a case\narea: yaml\nfeatures: [yaml]\nsource: hand-written\n-- case.yaml --\n-- extra.yml --\nx: 1\n-- .gitlab-ci.yml --\n" + entry
}

// Input n of a seed number is the same bytes in every run, and stays inside one file.
func TestInputsAreReproducible(t *testing.T) {
	seeds, err := readSeeds("../../testdata/compat/yaml", mustPin(t))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for n := range uint64(2000) {
		from, a, ok := makeInput(seeds, 7, n)
		from2, b, ok2 := makeInput(seeds, 7, n)
		if from != from2 || a != b || ok != ok2 {
			t.Fatalf("input %d differs between two runs", n)
		}
		if ok {
			if _, err := compat.ParseCase(a, mustPin(t)); err != nil {
				t.Fatalf("input %d from %s is no case: %v", n, from, err)
			}
		}
		seen[a] = true
	}
	if len(seen) < 1900 {
		t.Errorf("only %d different inputs of 2000", len(seen))
	}
}

func mustPin(t *testing.T) compat.Pin {
	t.Helper()
	data, err := os.ReadFile("../../gitlab-pin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pin, err := compat.ParsePin(string(data))
	if err != nil {
		t.Fatal(err)
	}
	return pin
}

// A run writes the same findings whatever the batch size, fails on an unknown
// divergence and passes once it is listed.
func TestRun(t *testing.T) {
	t.Setenv("DIFFFUZZ_FAKE_ORACLE", "1")
	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("cases/yaml/a.txtar", archiveOf("a:\n  b: \"c\"\n  d: e\nf: [1, 2]\n"))
	o := options{seed: 1, count: 200, batch: 200, command: os.Args[0], cases: filepath.Join(dir, "cases"),
		pin: write("pin.yaml", "version: 19.7.0\nedition: ee\n"), known: write("known.txt", "# none\n"), out: filepath.Join(dir, "one")}
	unknown, err := run(o, acceptAll{}, io.Discard)
	if err != nil || unknown != 1 {
		t.Fatalf("unknown %d, %v", unknown, err)
	}
	found := func(out string) string {
		ps, _ := filepath.Glob(filepath.Join(out, classAccept, "*"))
		var b bytes.Buffer
		for _, p := range ps {
			data, _ := os.ReadFile(p)
			fmt.Fprintf(&b, "%s\n%s\n", filepath.Base(p), data)
		}
		return b.String()
	}
	one := found(o.out)
	for _, want := range []string{"class: accept-differs", "inputs with it: ", "found: seed 1, input ", `errors: "bad 12"`, "valid: true"} {
		if !strings.Contains(one, want) {
			t.Errorf("no %q in the finding:\n%s", want, one)
		}
	}
	o.batch, o.out = 7, filepath.Join(dir, "two")
	o.known = write("known2.txt", "# why\naccept-differs: GitLab [\"bad #\"], tool []\n  a reason\n")
	if unknown, err = run(o, acceptAll{}, io.Discard); err != nil || unknown != 0 {
		t.Fatalf("known: unknown %d, %v", unknown, err)
	}
	if two := found(o.out); two != one {
		t.Errorf("the batch size changes the findings:\n%s\n---\n%s", one, two)
	}
	if s, _ := os.ReadFile(filepath.Join(o.out, "summary.txt")); !strings.Contains(string(s), "200 inputs") || !strings.Contains(string(s), "known: a reason") {
		t.Errorf("summary:\n%s", s)
	}
	o.count = 0
	if _, err := run(o, acceptAll{}, io.Discard); err == nil {
		t.Error("a run without a budget must be refused")
	}
}

// One input that ends the oracle's process costs that input only.
func TestOracleCrash(t *testing.T) {
	z := testFuzzer(t)
	in := make([]string, 10)
	for i := range in {
		in[i] = archiveOf("a: 1\n")
	}
	in[2], in[5] = archiveOf("a: CRASH\n"), archiveOf("a: REFUSE\n")
	recs, err := z.oracle.record(in)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range recs {
		if refused := i == 2 || i == 5; refused != (r.refused != "") || refused == (r.archive != "") {
			t.Errorf("input %d: %+v", i, r)
		}
	}
	if !strings.Contains(recs[2].refused, "SystemStackError") || recs[5].refused != "TypeError: no" {
		t.Errorf("reasons: %q, %q", recs[2].refused, recs[5].refused)
	}
	in = []string{archiveOf("a: CRASH\n"), in[0], in[1]}
	if recs, err = z.oracle.record(in); err != nil || recs[0].refused == "" || recs[1].archive == "" || recs[2].archive == "" {
		t.Errorf("a crash on the first input: %+v, %v", recs, err)
	}
	z.oracle.command = []string{"false"}
	if _, err := z.oracle.record(in); err == nil {
		t.Error("an oracle that only fails must be an error, not refusals")
	}
	z.oracle.command = []string{"/no/such/oracle"}
	if _, err := z.oracle.record(in[:1]); err == nil {
		t.Error("a missing oracle must be an error, not a refusal")
	}
}

func TestMinimize(t *testing.T) {
	z := testFuzzer(t)
	lines := strings.Repeat("a: 1\n", 17) + "b: \"x\"\n" + strings.Repeat("c: 1\n", 9) + "d:\te\n" + strings.Repeat("f: 1\n", 12)
	recs, err := z.oracle.record([]string{archiveOf(lines)})
	if err != nil {
		t.Fatal(err)
	}
	v, err := judge(recs[0].archive, z.pin, z.engine)
	if err != nil || v.class != classAccept {
		t.Fatalf("%+v, %v", v, err)
	}
	f := &finding{verdict: v, archive: recs[0].archive}
	if err := z.minimize([]*finding{f}); err != nil {
		t.Fatal(err)
	}
	c, err := compat.ParseCase(f.minimal, z.pin)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Files) != 1 || c.Files[0].Data != "b: \"x\"\nd:\te\n" || c.Expected == nil {
		t.Errorf("minimal:\n%s", f.minimal)
	}
}

// An answer the tool does not give is counted, never a finding.
func TestJudgeNotChecked(t *testing.T) {
	rec := func(result string) string {
		return archiveOf("a: 1\n-- " + testPin.ExpectedName() + " --\n" + result + "\n")
	}
	valid := `{"stamp": {}, "valid": true, "errors": [], "warnings": []}`
	syntax := `{"stamp": {}, "valid": false, "errors": ["(<unknown>): x at line 2 column 4"], "warnings": [], "yaml_error": {"line": 2, "column": 4}}`
	both := compat.FieldErrors | compat.FieldYAMLError
	for name, tt := range map[string]struct {
		recording string
		obs       compat.Observed
		class     string
		reasons   string
	}{
		"unsupported": {valid, compat.Observed{Unsupported: true, Blocked: []string{"expr", "case.context.A", "case.context.B"}}, "", "expr case.context"},
		"partial":     {valid, compat.Observed{Implemented: compat.FieldWarnings, Blocked: []string{"expr"}}, "", "expr"},
		"text":        {syntax, compat.Observed{Implemented: both, Errors: []string{"(<unknown>): y at line 2 column 4"}, YAMLError: &compat.YAMLError{Line: 2, Column: 4}}, classText, ""},
		"position":    {syntax, compat.Observed{Implemented: both, Errors: []string{"(<unknown>): x at line 3 column 4"}, YAMLError: &compat.YAMLError{Line: 3, Column: 4}}, classPosition, ""},
		"other error": {syntax, compat.Observed{Implemented: both, Errors: []string{"z"}}, classError, ""},
		"no syntax error": {valid, compat.Observed{Implemented: both | compat.FieldValid, Errors: []string{"(<unknown>): x at line 2 column 4"},
			YAMLError: &compat.YAMLError{Line: 2, Column: 4}}, classAccept, ""},
	} {
		v, err := judge(rec(tt.recording), testPin, fixed(tt.obs))
		if err != nil || v.class != tt.class || strings.Join(v.notChecked, " ") != tt.reasons {
			t.Errorf("%s: class %q, reasons %q, %v", name, v.class, v.notChecked, err)
		}
	}
	if v, err := judge(rec(valid), testPin, panics{}); err != nil || v.class != classPanic {
		t.Errorf("a panic is a finding: %+v, %v", v, err)
	}
}

type fixed compat.Observed

func (f fixed) Run(*compat.Case) compat.Observed { return compat.Observed(f) }

type panics struct{}

func (panics) Run(*compat.Case) compat.Observed { panic("boom") }

func TestReadKnown(t *testing.T) {
	if _, err := readKnown("known.txt"); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"sig\n", "  reason\n", "a\nb\n  r\n", "a\n  r\na\n  r\n"} {
		p := filepath.Join(t.TempDir(), "k")
		if err := os.WriteFile(p, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readKnown(p); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

// A refused input is grouped by what raised and where; only a crash of GitLab the recorder does
// not know fails the run, and minimising keeps the group.
func TestJudgeRefused(t *testing.T) {
	const utf8Error = "ArgumentError: invalid byte sequence in UTF-8"
	crash := fixed(compat.Observed{Implemented: compat.FieldValid, Errors: []string{crashError}})
	for name, tt := range map[string]struct {
		entry, refused, frame string
		engine                compat.Engine
		class, signature      string
	}{
		"crash":        {"a: 1\n", "TypeError: can't convert 12 into Float", "lib/a.rb:3", acceptAll{}, classCrash, "gitlab-crash: TypeError: can't convert # into Float at lib/a.rb:3; the tool answers normally"},
		"quoted value": {"a: 1\n", `KeyError: "a \"b" x`, "lib/a.rb:3", fixed{Unsupported: true}, classCrash, `gitlab-crash: KeyError: "*" x at lib/a.rb:3; the tool does not check it`},
		"tool crash":   {"a: 1\n", "E: x", "lib/a.rb:3", crash, classCrash, "gitlab-crash: E: x at lib/a.rb:3; the tool reports a crash"},
		"tool panic":   {"a: 1\n", "E: x", "lib/a.rb:3", panics{}, classCrash, "gitlab-crash: E: x at lib/a.rb:3; the tool panics"},
		"tracked":      {"a: 1\n", "OracleRunner::CaseError: GitLab reported an exception: #<E: x>", "lib/a.rb:3", acceptAll{}, classCrash, "gitlab-crash: E: x at lib/a.rb:3; the tool answers normally"},
		"lint":         {"a: 1\n", lintCrash + "E: x", "lib/a.rb:3", fixed{Unsupported: true}, classRefused, "refused: " + lintCrash + "E: x at lib/a.rb:3"},
		"lint, wrong":  {"a: 1\n", lintCrash + "E: x", "lib/a.rb:3", acceptAll{}, classCrash, "gitlab-crash: E: x at lib/a.rb:3; the tool answers normally"},
		"variable":     {"a: 1\n", "NameError: `@a:b' is not allowed as an instance variable name", "lib/a.rb:3", fixed{Unsupported: true}, classCrash, "gitlab-crash: NameError: `@*' is not allowed as an instance variable name at lib/a.rb:3; the tool does not check it"},
		"recorder":     {"a: 1\n", "OracleFake::Unmodelled: oracle: remote URL https://e.com/x is not declared", "tools/oracle/lib/x.rb:3", acceptAll{}, classRefused, "refused: OracleFake::Unmodelled: oracle: remote URL * at tools/oracle/lib/x.rb:3"},
		"no place":     {"a: 1\n", "the oracle's process ended: signal: killed", "", acceptAll{}, classRefused, "refused: the oracle's process ended: signal: killed at an unknown place"},
		"bytes":        {"a: \xff\n", utf8Error, "lib/a.rb:3", acceptAll{}, classRefused, "refused: the input is not valid UTF-8"},
		"valid bytes":  {"a: 1\n", utf8Error, "lib/a.rb:3", acceptAll{}, classCrash, "gitlab-crash: ArgumentError: invalid byte sequence in UTF-# at lib/a.rb:3; the tool answers normally"},
	} {
		v, err := judgeRefused(archiveOf(tt.entry), recording{refused: tt.refused, frame: tt.frame}, testPin, tt.engine)
		if err != nil || v.class != tt.class || v.signature != tt.signature {
			t.Errorf("%s: %q %q, %v", name, v.class, v.signature, err)
		}
	}
}

// The oracle's line gives the place, and a run with a new crash fails until known.txt lists it.
func TestRunRefused(t *testing.T) {
	t.Setenv("DIFFFUZZ_FAKE_ORACLE", "1")
	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	o := options{seed: 1, count: 20, batch: 20, command: os.Args[0], cases: filepath.Join(dir, "cases"),
		pin: write("pin.yaml", "version: 19.7.0\nedition: ee\n"), known: write("known.txt", ""), out: filepath.Join(dir, "out")}
	for _, tt := range []struct {
		word, known, want string
		unknown           int
	}{
		{"REFUSE", "", "no crash of GitLab", 0},
		{"GITLAB", "", "UNKNOWN", 1},
		{"GITLAB", "gitlab-crash: TypeError: no at lib/a.rb:12; the tool answers normally\n  a reason\n", "known: a reason", 0},
	} {
		// Far from the lines a mutation is likely to break.
		write("cases/yaml/a.txtar", archiveOf("a: "+tt.word+"\n"+strings.Repeat("b: 1\n", 200)))
		write("known.txt", tt.known)
		unknown, err := run(o, acceptAll{}, io.Discard)
		summary, _ := os.ReadFile(filepath.Join(o.out, "summary.txt"))
		if err != nil || unknown != tt.unknown || !strings.Contains(string(summary), tt.want) {
			t.Errorf("%s: unknown %d, %v\n%s", tt.word, unknown, err, summary)
		}
		smallest, _ := filepath.Glob(filepath.Join(o.out, "*", "*[0-9a-f].txtar"))
		ok := false
		for _, p := range smallest {
			if data, _ := os.ReadFile(p); strings.HasSuffix(string(data), "-- .gitlab-ci.yml --\na: "+tt.word+"\n") {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s: no minimised input among %q", tt.word, smallest)
		}
	}
}
