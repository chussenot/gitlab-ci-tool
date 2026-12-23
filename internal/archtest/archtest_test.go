package archtest

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func p(rel string) string { return Module + "/internal/" + rel }

// TestModuleArchitecture runs the checker on the real import graph.
func TestModuleArchitecture(t *testing.T) {
	cmd := exec.Command("go", "list", "-e", "-json=ImportPath,Imports", "./internal/...")
	cmd.Dir = "../.."
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	graph := map[string][]string{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for dec.More() {
		var pk struct {
			ImportPath string
			Imports    []string
		}
		if err := dec.Decode(&pk); err != nil {
			t.Fatal(err)
		}
		graph[pk.ImportPath] = pk.Imports
	}
	if len(graph) == 0 {
		t.Fatal("go list found no package under internal/")
	}
	for _, v := range Check(graph) {
		t.Error(v)
	}
}

func rules(vs []Violation) string {
	var s []string
	for _, v := range vs {
		s = append(s, v.Pkg+":"+v.Rule)
	}
	return strings.Join(s, ",")
}

func TestCheckNegative(t *testing.T) {
	tests := []struct {
		name  string
		graph map[string][]string
		want  string
	}{
		{"clean", map[string][]string{
			p("prov"): {"fmt"}, p("tree"): {p("prov")}, p("engine"): {p("include"), p("tree")},
			p("include"): {p("interp"), p("yamlx"), p("source")}, p("source"): {"os", "net/http", "os/exec"},
			p("cli"): {"os", p("engine")}, p("compat"): {"os", p("cli")}, p("archtest"): {"os/exec"},
			p("source/worktree"): {"os", p("source")},
		}, ""},
		{"upward import", map[string][]string{p("tree"): {p("engine")}, p("engine"): {}}, "tree:layering"},
		{"L1 imports L2", map[string][]string{p("rules"): {p("interp")}, p("interp"): {}}, "rules:layering"},
		{"L0 imports L1", map[string][]string{p("prov"): {p("yamlx")}, p("yamlx"): {}}, "prov:layering"},
		{"unlisted package", map[string][]string{p("mystery"): {}}, "mystery:unlisted"},
		{"import of unlisted package", map[string][]string{p("engine"): {p("mystery")}}, "engine:unlisted"},
		{"import of compat", map[string][]string{p("engine"): {p("compat")}}, "engine:unlisted"},
		{"os in tree", map[string][]string{p("tree"): {"os"}}, "tree:io"},
		{"net in engine", map[string][]string{p("engine"): {"net"}}, "engine:io"},
		{"net/http in render", map[string][]string{p("render"): {"net/http"}}, "render:io"},
		{"os/exec in rubycompat/fnmatch", map[string][]string{p("rubycompat/fnmatch"): {"os/exec"}}, "rubycompat/fnmatch:io"},
		{"stage imports stage", map[string][]string{p("extends"): {p("reference")}, p("reference"): {}}, "extends:stage"},
		{"interp imports include", map[string][]string{p("interp"): {p("include")}, p("include"): {}}, "interp:stage"},
		{"io-free std imports pass", map[string][]string{p("tree"): {"io", "io/fs", "fmt", "strings"}}, ""},
		{"non-internal package ignored", map[string][]string{Module + "/cmd/x": {"os"}}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := rules(Check(tc.graph)); got != tc.want {
				t.Errorf("violations = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestLayerTableMatchesArchitecture keeps the table honest: every package named in
// architecture.md §4.1's layer diagram is present, at the right layer.
func TestLayerTableMatchesArchitecture(t *testing.T) {
	want := map[string]int{
		"cli": 5, "explain": 4, "render": 4, "simulate": 4, "engine": 3,
		"include": 2, "extends": 2, "reference": 2, "edgestages": 2, "inject": 2, "entry/keyword": 2, "normalize": 2, "logic": 2, "interp": 2,
		"source": 1, "rules": 1, "entry": 1, "expr": 1, "vars": 1, "yamlx": 1,
		"prov": 0, "tree": 0, "diag": 0, "evalctx": 0, "gitlabversion": 0, "rubycompat/fnmatch": 0, "yamlx/libyaml": 0, "sanitize": 0,
	}
	for pkg, l := range want {
		if got, ok := layerOf(pkg); !ok || got != l {
			t.Errorf("layerOf(%q) = %d,%v; want %d", pkg, got, ok, l)
		}
	}
}
