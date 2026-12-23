package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sample = `# c
version: 1
entries:
  - go: internal/a/a.go
    note: "partial"
    upstream:
      - path: lib/x.rb
        lines: 2-3
      - path: lib/y.rb
  - go: internal/b
    upstream:
      - path: lib/z.rb
`

func TestParseMap(t *testing.T) {
	m, err := ParseMap(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != 2 || m.Entries[0].Upstream[0].From != 2 || m.Entries[0].Note != "partial" {
		t.Fatalf("parsed %+v", m.Entries)
	}
	if got := strings.Join(m.UpstreamPaths(), ","); got != "lib/x.rb,lib/y.rb,lib/z.rb" {
		t.Errorf("paths = %s", got)
	}
	if !m.Covers("internal/b/sub.go", "lib/z.rb") || m.Covers("internal/a/a.go", "lib/z.rb") {
		t.Error("Covers wrong")
	}
	if _, err := ParseMap(strings.NewReader("version: 1\nentries: []\n")); err != nil {
		t.Errorf("empty map: %v", err)
	}
}

func TestParseMapRejects(t *testing.T) {
	for name, in := range map[string]string{
		"no version":     "entries: []\n",
		"unknown key":    "version: 1\nentries: []\nfoo: bar\n",
		"no upstream":    "version: 1\nentries:\n  - go: a.go\n",
		"bad lines":      "version: 1\nentries:\n  - go: a.go\n    upstream:\n      - path: x\n        lines: 5-2\n",
		"duplicate go":   "version: 1\nentries:\n  - go: a.go\n    upstream:\n      - path: x\n  - go: a.go\n    upstream:\n      - path: y\n",
		"tab":            "version: 1\nentries:\n\t- go: a.go\n",
		"unknown nested": "version: 1\nentries:\n  - go: a.go\n    bogus: 1\n",
	} {
		if _, err := ParseMap(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParsePin(t *testing.T) {
	p, err := ParsePin(strings.NewReader("version: 19.7\ncommit: e550935b1397d0dc9aac49ed0f18e585e5732e27\n"))
	if err != nil || p.Version != "19.7" {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := ParsePin(strings.NewReader("commit: abc\n")); err == nil {
		t.Error("short commit accepted")
	}
}

func TestHeaders(t *testing.T) {
	src := "// Copyright\n// Upstream: lib/a.rb\n// Upstream: lib/b.rb:3-9\n\npackage x\n\n// Upstream: lib/ignored.rb\n"
	if got := strings.Join(Headers([]byte(src)), ","); got != "lib/a.rb,lib/b.rb" {
		t.Errorf("headers = %s", got)
	}
}

// TestUnmappedHeaderFails is the convention's gate: a Go file with an Upstream
// header the map does not list is reported.
func TestUnmappedHeaderFails(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/p/ported.go", "// Upstream: lib/gitlab/ci/foo.rb\npackage p\n")
	write("internal/p/ported_test.go", "// Upstream: lib/ignored.rb\npackage p\n")
	empty, _ := ParseMap(strings.NewReader("version: 1\nentries: []\n"))
	got, err := UnmappedHeaders(root, empty)
	if err != nil || len(got) != 1 || !strings.Contains(got[0], "internal/p/ported.go") {
		t.Fatalf("got %v, %v", got, err)
	}
	mapped, _ := ParseMap(strings.NewReader("version: 1\nentries:\n  - go: internal/p\n    upstream:\n      - path: lib/gitlab/ci/foo.rb\n"))
	if got, _ := UnmappedHeaders(root, mapped); len(got) != 0 {
		t.Errorf("mapped header reported: %v", got)
	}
	if probs := Check(root, "", mapped); len(probs) != 0 {
		t.Errorf("Check: %v", probs)
	}
	ee, _ := ParseMap(strings.NewReader("version: 1\nentries:\n  - go: internal/p\n    upstream:\n      - path: lib/gitlab/ci/foo.rb\n      - path: ee/lib/ee/foo.rb\n"))
	if probs := Check(root, "", ee); len(probs) != 1 || !strings.Contains(probs[0], "under ee/") {
		t.Errorf("an ee/ upstream is not refused: %v", probs)
	}
}

// TestRepositoryMap checks the real map and the real internal/ tree: every
// Upstream header in the repository is listed, and every mapped Go path exists.
func TestRepositoryMap(t *testing.T) {
	root := "../.."
	m, err := loadMap(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadPin(root); err != nil {
		t.Fatal(err)
	}
	for _, p := range Check(root, "", m) {
		t.Error(p)
	}
}

func TestCheckAgainstGitlabAndDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root, gl := t.TempDir(), t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", gl, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	must := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	must(filepath.Join(gl, "lib/a.rb"), "1\n2\n3\n")
	must(filepath.Join(gl, "lib/b.rb"), "x\n")
	must(filepath.Join(gl, "lib/unmapped.rb"), "x\n")
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	must(filepath.Join(gl, "lib/a.rb"), "1\n2\n3\n4\n")
	must(filepath.Join(gl, "lib/unmapped.rb"), "y\n")
	git("commit", "-q", "-am", "two")
	must(filepath.Join(root, "internal/p/p.go"), "package p\n")
	m, err := ParseMap(strings.NewReader("version: 1\nentries:\n  - go: internal/p/p.go\n    upstream:\n      - path: lib/a.rb\n        lines: 1-3\n      - path: lib/b.rb\n"))
	if err != nil {
		t.Fatal(err)
	}
	if probs := Check(root, gl, m); len(probs) != 0 {
		t.Fatalf("clean map: %v", probs)
	}
	got, err := ChangedFiles(gl, "HEAD~1", "HEAD", m)
	if err != nil || strings.Join(got, ",") != "lib/a.rb" {
		t.Errorf("diff = %v, %v (want only the mapped, changed lib/a.rb)", got, err)
	}
	bad, _ := ParseMap(strings.NewReader("version: 1\nentries:\n  - go: internal/gone.go\n    upstream:\n      - path: lib/a.rb\n        lines: 1-9\n      - path: lib/missing.rb\n"))
	if probs := Check(root, gl, bad); len(probs) != 3 {
		t.Errorf("want 3 problems (Go path, line range, missing upstream), got %v", probs)
	}
	if probs := Check(root, "", bad); len(probs) != 1 {
		t.Errorf("without a checkout only the Go path is checked, got %v", probs)
	}
}

// TestGemAndVerbatimSources: a gem: source is checked against Gemfile.lock,
// and a mapped non-Go file must be a byte-for-byte copy of its upstream.
func TestGemAndVerbatimSources(t *testing.T) {
	root, gl := t.TempDir(), t.TempDir()
	write := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(gl, "Gemfile.lock"), "GEM\n  specs:\n    json_schemer (2.4.0)\n      hana (~> 1.3)\n")
	write(filepath.Join(gl, "lib/s.json"), "{}\n")
	write(filepath.Join(root, "internal/p/p.go"), "package p\n")
	write(filepath.Join(root, "internal/p/s.json"), "{}\n")
	m, err := ParseMap(strings.NewReader("version: 1\nentries:\n  - go: internal/p/p.go\n    upstream:\n      - path: gem:json_schemer-2.4.0/lib/json_schemer/result.rb\n  - go: internal/p/s.json\n    upstream:\n      - path: lib/s.json\n"))
	if err != nil {
		t.Fatal(err)
	}
	if probs := Check(root, gl, m); len(probs) != 0 {
		t.Fatalf("clean map: %v", probs)
	}
	write(filepath.Join(root, "internal/p/s.json"), "{ }\n")
	bad, _ := ParseMap(strings.NewReader("version: 1\nentries:\n  - go: internal/p/p.go\n    upstream:\n      - path: gem:json_schemer-2.5.0/lib/json_schemer/result.rb\n      - path: gem:json_schemer/lib/x.rb\n  - go: internal/p/s.json\n    upstream:\n      - path: lib/s.json\n"))
	if probs := Check(root, gl, bad); len(probs) != 3 {
		t.Errorf("want 3 problems (unpinned version, malformed gem path, changed copy), got %v", probs)
	}
}

func TestInventory(t *testing.T) {
	root, gl := t.TempDir(), t.TempDir()
	for p, body := range map[string]string{
		filepath.Join(root, "tools/upstream/unsupported-entries.txt"): "# c\nee/lib/gitlab/ci/config/entry/x.rb | EE, later\nlib/gitlab/ci/config/entry/a.rb | stale\nee/lib/gitlab/ci/config/entry/y.rb\n",
		filepath.Join(gl, "lib/gitlab/ci/config/entry/a.rb"):          "",
		filepath.Join(gl, "lib/gitlab/ci/config/entry/new.rb"):        "",
		filepath.Join(gl, "ee/lib/gitlab/ci/config/entry/x.rb"):       "",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := ParseMap(strings.NewReader("version: 1\nentries:\n  - go: internal/p/p.go\n    upstream:\n      - path: lib/gitlab/ci/config/entry/a.rb\n"))
	if err != nil {
		t.Fatal(err)
	}
	probs := strings.Join(Inventory(root, gl, m), "\n")
	for _, want := range []string{"a.rb is ported", "y.rb\" needs a reason", "entry/new.rb is neither ported", "y.rb is not an entry file"} {
		if !strings.Contains(probs, want) {
			t.Errorf("missing %q in\n%s", want, probs)
		}
	}
	if strings.Contains(probs, "x.rb") && !strings.Contains(probs, "y.rb") {
		t.Errorf("x.rb is listed and present: %s", probs)
	}
}

func TestTreeDiff(t *testing.T) {
	before, after := t.TempDir(), t.TempDir()
	write := func(dir, name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{before, after} {
		write(dir, "lib/same.rb", "a")
	}
	write(before, "lib/changed.rb", "a")
	write(after, "lib/changed.rb", "b")
	write(before, "lib/removed.rb", "a")
	write(after, "lib/added.rb", "a")
	write(after, "Gemfile.lock", "specs:\n    g (2.0)\n")
	m := &Map{Entries: []Entry{{Go: "x", Upstream: []Source{
		{Path: "gem:g-1.0/lib/g.rb"},
		{Path: "lib/added.rb"}, {Path: "lib/changed.rb"}, {Path: "lib/nowhere.rb"}, {Path: "lib/removed.rb"}, {Path: "lib/same.rb"},
	}}}}
	got, err := TreeDiff(before, after, m)
	want := []string{"changed\tgem:g-1.0/lib/g.rb", "added\tlib/added.rb", "changed\tlib/changed.rb", "absent\tlib/nowhere.rb", "removed\tlib/removed.rb"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("TreeDiff = %q, %v; want %q", got, err, want)
	}
	if _, err := TreeDiff(before, filepath.Join(after, "nope"), m); err == nil {
		t.Error("a missing tree: want error")
	}
}
