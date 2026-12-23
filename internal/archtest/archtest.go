// Package archtest enforces the architecture's dependency rules (architecture.md
// §4.1) on every package under internal/. It holds no production code: the
// layer table lives here, once, and the test in archtest_test.go runs Check on
// the module's real import graph. Check is a pure function of
// package -> imports data so negative tests can feed it synthetic graphs.
package archtest

import (
	"fmt"
	"sort"
	"strings"
)

// Module is the module path every package path is relative to.
const Module = "github.com/chussenot/gitlab-ci-tool"

// layers is the layer table of architecture.md §4.1: the one place it is
// encoded. Keys are package paths relative to internal/. A key ending in "/*"
// covers that directory's descendants. Packages that do not exist yet are
// listed on purpose: every later package is checked from its first commit.
var layers = map[string]int{
	// L5
	"cli": 5,
	// L4
	"explain": 4, "render": 4, "simulate": 4,
	// L3
	"engine": 3,
	// L2
	"include": 2, "extends": 2, "reference": 2, "edgestages": 2, "inject": 2,
	"entry/keyword": 2, "normalize": 2, "logic": 2, "interp": 2,
	// L1
	"source": 1, "source/*": 1, "rules": 1, "entry": 1, "entryrewrite": 1, "expr": 1, "inputs": 1, "vars": 1, "yamlx": 1,
	// L0
	"prov": 0, "tree": 0, "diag": 0, "evalctx": 0, "gitlabversion": 0,
	"rubycompat": 0, "rubycompat/*": 0, "yamlx/libyaml": 0, "jsonschema": 0, "sanitize": 0,
}

// Unchecked are packages outside the layer table. They may import any table
// package, but no table package may import them: archtest is this test,
// compat is the fixture runner, which drives the whole engine, bench the
// benchmarks, which do too, and invariants checks the provenance and
// determinism invariants on engine runs.
var Unchecked = []string{"archtest", "bench", "compat", "invariants"}

// ioAllowed may import os, net and os/exec in non-test files: the one source
// of I/O, and the CLI. Unchecked packages are exempt too.
var ioAllowed = []string{"source", "cli"}

// forbiddenIO reports whether a standard-library import is an I/O boundary.
func forbiddenIO(path string) bool {
	return path == "os" || path == "os/exec" || path == "net" || strings.HasPrefix(path, "net/")
}

// l2Edges are the only imports allowed between two L2 packages: stage packages
// do not import each other, except include, which calls interp for each
// fetched document, and validates include:rules with entry/keyword's
// Entry::Include::Rules, as GitLab does.
var l2Edges = map[string][]string{"include": {"interp", "entry/keyword"}}

// Violation is one broken rule.
type Violation struct {
	Pkg  string // package, relative to internal/
	Rule string // "layering", "unlisted", "io" or "stage"
	Msg  string
}

func (v Violation) String() string { return fmt.Sprintf("internal/%s: [%s] %s", v.Pkg, v.Rule, v.Msg) }

// rel strips the module and internal/ prefix. ok is false for a path that is
// not under this module's internal/.
func rel(path string) (string, bool) {
	p, ok := strings.CutPrefix(path, Module+"/internal/")
	return p, ok
}

func under(pkg, dir string) bool { return pkg == dir || strings.HasPrefix(pkg, dir+"/") }

func isUnchecked(pkg string) bool {
	for _, u := range Unchecked {
		if under(pkg, u) {
			return true
		}
	}
	return false
}

// layerOf looks pkg up in the table, trying an exact entry then wildcards.
func layerOf(pkg string) (int, bool) {
	if l, ok := layers[pkg]; ok {
		return l, true
	}
	for d := pkg; strings.Contains(d, "/"); {
		d = d[:strings.LastIndex(d, "/")]
		if l, ok := layers[d+"/*"]; ok {
			return l, true
		}
	}
	return 0, false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Check applies every rule to graph, which maps a full import path of a
// package of this module to the import paths of its non-test files. It returns
// violations sorted by package then message.
func Check(graph map[string][]string) []Violation {
	var out []Violation
	for path, imports := range graph {
		pkg, ok := rel(path)
		if !ok {
			continue
		}
		if isUnchecked(pkg) {
			continue
		}
		from, listed := layerOf(pkg)
		if !listed {
			out = append(out, Violation{pkg, "unlisted", "package is not in the layer table of architecture.md §4.1; add it to archtest.layers"})
			continue
		}
		ioOK := false
		for _, a := range ioAllowed {
			ioOK = ioOK || under(pkg, a)
		}
		for _, imp := range imports {
			if !ioOK && forbiddenIO(imp) {
				out = append(out, Violation{pkg, "io", fmt.Sprintf("imports %q; only source and cli perform I/O", imp)})
			}
			target, ok := rel(imp)
			if !ok {
				continue
			}
			to, listed := layerOf(target)
			switch {
			case !listed:
				out = append(out, Violation{pkg, "unlisted", fmt.Sprintf("imports internal/%s, which is not in the layer table", target)})
			case to > from:
				out = append(out, Violation{pkg, "layering", fmt.Sprintf("L%d imports internal/%s (L%d): only lower layers may be imported", from, target, to)})
			case to == from && from == 2 && target != pkg && !contains(l2Edges[pkg], target):
				out = append(out, Violation{pkg, "stage", fmt.Sprintf("stage package imports stage package internal/%s; only include may import interp and entry/keyword", target)})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pkg != out[j].Pkg {
			return out[i].Pkg < out[j].Pkg
		}
		return out[i].Msg < out[j].Msg
	})
	return out
}
