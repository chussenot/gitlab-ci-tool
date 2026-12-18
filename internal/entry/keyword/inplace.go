// Upstream: lib/gitlab/ci/config/entry/job.rb
// Upstream: lib/gitlab/ci/config/entry/retry.rb
// Upstream: lib/gitlab/ci/config/entry/allow_failure.rb
// Upstream: lib/gitlab/ci/config/entry/artifacts.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// inPlace gives, for the classes whose #value writes into their own config
// hash, that hash once #value has run. Config#to_hash is that very hash, so
// GitLab's merged YAML shows it.
//
// Release#value and Release::Assets#value write too, but what they write is
// what was there: Links composes no entry (its config is an Array, which
// Configurable#compose! skips), so links_value is the links config itself.
var inPlace = map[*entry.Def]func(*entry.Node) *tree.Node{
	// FullRetry#value is `super.tap { |config| ... }`: super is the leaf's
	// @config, so the wrapped when/exit_codes and the deleted nil exit_codes
	// are written into it. SimpleRetry builds a new hash.
	FullRetry: (*entry.Node).Value,
	// AllowFailure#value assigns @config[:exit_codes] and returns @config.
	AllowFailure: (*entry.Node).Value,
	// Artifacts#value assigns @config[:reports] = reports_value (a new,
	// compacted hash), then returns @config.compact, a copy: only reports is
	// written back. Job#artifacts_with_pages_publish_path's
	// `artifacts[:paths] ||= []` writes into that copy, not the config.
	Artifacts: func(n *entry.Node) *tree.Node {
		rv := n.ChildValue("reports")
		if !n.Has("reports") || rv == nil {
			return n.Config()
		}
		return merged(n, n.Config(), false, kv{"reports", rv})
	},
}

// InPlace returns merged as GitLab's Config#to_hash holds it once
// Config#jobs has read every job's value: the configs of the retry,
// allow_failure and artifacts entries a job reads (its own, or the one it
// inherits from `default:`, at `default:`'s path) replaced by what their
// #value writes into them, each new value with a normalize derivation. res is
// the Root entry run on merged. GitLab reads the jobs only when the
// configuration is valid, so merged itself is returned when res has an
// error. A job's value reads retry and allow_failure when defined and
// artifacts always (Job#value); a bridge reads none of them.
func InPlace(merged *tree.Node, res *entry.Result) *tree.Node {
	if res == nil || res.Raised || len(res.Errors) > 0 || res.Root == nil {
		return merged
	}
	jobs := res.Root.Child("jobs")
	if jobs == nil {
		return merged
	}
	seen := map[*entry.Node]bool{}
	for _, job := range jobs.Children() {
		if job.Def() != Job {
			continue
		}
		for _, key := range []string{"retry", "allow_failure", "artifacts"} {
			c := job.Child(key)
			if !c.Specified() || seen[c] || inPlace[c.Def()] == nil {
				continue
			}
			f := inPlace[c.Def()]
			seen[c] = true // an entry inherited from default: is written once
			if v := f(c); v != c.Config() {
				merged = setAt(merged, c.Path(), 0, v)
			}
		}
	}
	return merged
}

// setAt returns n with the value at the key path p[i:] replaced by v; the
// maps on the way keep their derivation (Ruby mutates them in place). A key
// is found as tree.Lookup finds it, a Symbol first.
func setAt(n *tree.Node, p prov.Path, i int, v *tree.Node) *tree.Node {
	if i == p.Len() {
		return v
	}
	m := n.Map()
	if m == nil || p.At(i).IsIndex() {
		return n // shortcut: entries only rewrite under map keys
	}
	name := p.At(i).Key()
	var key, old *tree.Node
	for k, val := range m.All() {
		if tree.KeyString(k) == name && (key == nil || k.Kind() == tree.KindSym && key.Kind() != tree.KindSym) {
			key, old = k, val
		}
	}
	if key == nil {
		return n
	}
	b := m.Builder()
	b.Set(key, setAt(old, p, i+1, v))
	return n.WithMap(b.Freeze())
}
