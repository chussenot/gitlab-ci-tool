// Package entryrewrite finds the keys GitLab's typed entries rewrite in place
// in the merged configuration.
//
// GitLab's Config#to_hash is the very hash the typed entries keep as their own
// config, and a few entries normalise it when their value is read:
// artifacts:reports (each report path becomes an array, a null one is
// dropped), retry (when and exit_codes become arrays, a null exit_codes is
// deleted) and allow_failure:exit_codes (an array). internal/entry/keyword's
// InPlace reproduces them from the entry stage; this package says where the
// tool cannot yet tell what GitLab's merged YAML holds. (release:assets is
// written too, but with what it already held: it is never a difference.)
//
// The rewriting entries are lib/gitlab/ci/config/entry/{artifacts,retry,
// allow_failure}.rb, each in #value.
//
// The package sits below the compatibility runner and the command line so that
// both share one detection.
package entryrewrite

import (
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// rewritten are the key paths, job-relative, an entry may rewrite.
var rewritten = [][]string{
	{"artifacts", "reports"},
	{"allow_failure", "exit_codes"},
	{"retry", "when"},
	{"retry", "exit_codes"},
}

// Keys returns the sorted, distinct key paths (such as "artifacts:reports")
// that some top-level entry of merged holds and a typed entry may rewrite, or
// nil when there is none. merged is the merged configuration.
func Keys(merged *tree.Node) []string {
	var found []string
	for _, p := range paths(merged) {
		found = append(found, p.GitLab()[len(p.At(0).Key())+1:])
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// Unsettled returns, in merged order, the paths of merged (such as
// build.artifacts.reports) that a typed entry may rewrite and the entry stage
// could not settle: those at or below a path in tools, the paths of its TOOL
// diagnostics (a job or a keyword the tool does not build, so whose value it
// does not read).
func Unsettled(merged *tree.Node, tools []prov.Path) []prov.Path {
	var out []prov.Path
	for _, p := range paths(merged) {
		if slices.ContainsFunc(tools, p.HasPrefix) {
			out = append(out, p)
		}
	}
	return out
}

// paths returns, in merged order, the paths of merged a typed entry may
// rewrite. A hidden job (a name starting with ".") is an Entry::Hidden, a leaf
// whose config no entry rewrites.
func paths(merged *tree.Node) []prov.Path {
	m := merged.Map()
	if m == nil {
		return nil
	}
	var out []prov.Path
	for name, job := range m.All() {
		if strings.HasPrefix(tree.KeyString(name), ".") {
			continue
		}
		for _, path := range rewritten {
			if has(job, path) {
				out = append(out, prov.KeyPath(append([]string{tree.KeyString(name)}, path...)...))
			}
		}
	}
	return out
}

func has(n *tree.Node, path []string) bool {
	for _, k := range path {
		var ok bool
		if n, ok = n.Get(k); !ok {
			return false
		}
	}
	return true
}
