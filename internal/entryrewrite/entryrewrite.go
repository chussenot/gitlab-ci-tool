// Package entryrewrite finds the keys GitLab's typed entries rewrite in place
// in the merged configuration.
//
// GitLab's Config#to_hash is the very hash the typed entries keep as their own
// config, and a few entries normalise it when their value is read:
// artifacts:reports (each report path becomes an array), retry (when and
// exit_codes become arrays, a null exit_codes is deleted),
// allow_failure:exit_codes (an array) and release:assets (its links). Which
// jobs are rewritten depends on the entry being valid, so until entry
// validation exists (stage 6) the tool cannot say what GitLab's merged YAML
// holds for a job using one of these keys.
//
// The rewriting entries are lib/gitlab/ci/config/entry/{artifacts,retry,
// allow_failure,release}.rb and release/assets.rb, each in #value.
//
// The package sits below the compatibility runner and the command line so that
// both share one detection.
package entryrewrite

import (
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// rewritten are the key paths, job-relative, an entry may rewrite.
var rewritten = [][]string{
	{"artifacts", "reports"},
	{"allow_failure", "exit_codes"},
	{"retry", "when"},
	{"retry", "exit_codes"},
	{"release", "assets"},
}

// Keys returns the sorted, distinct key paths (such as "artifacts:reports")
// that some top-level entry of merged holds and a typed entry may rewrite, or
// nil when there is none. merged is the merged configuration.
func Keys(merged *tree.Node) []string {
	m := merged.Map()
	if m == nil {
		return nil
	}
	var found []string
	for _, job := range m.All() {
		for _, path := range rewritten {
			if has(job, path) {
				found = append(found, path[0]+":"+path[1])
			}
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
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
