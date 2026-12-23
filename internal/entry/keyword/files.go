// Upstream: lib/gitlab/ci/config/entry/files.rb

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// filesDefaultMaxSize is Files::DEFAULT_MAX_SIZE.
const filesDefaultMaxSize = 2

// Files is Entry::Files, a cache key's `files:` or `files_commits:`. Its value
// is the paths without their leading slashes.
var Files = &entry.Def{
	Name:     "Files",
	Upstream: "lib/gitlab/ci/config/entry/files.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOfStrings()),
		entry.Validates("config", entry.Length(entry.LengthOpts{
			Min:      1,
			MaxFunc:  filesMaxSize,
			TooShort: "requires at least %{count} item",
			TooLong:  "has too many items (maximum is %{count})",
		})),
	},
	Value: func(n *entry.Node) *tree.Node {
		cfg := n.Config()
		if !assetIsSeq(cfg) {
			return cfg
		}
		items := cfg.ItemSlice()
		changed := false
		for i, it := range items {
			if s, ok := it.Text(); ok && assetIsString(it) && strings.HasPrefix(s, "/") {
				items[i] = tree.TextOf(it, false).WithText(strings.TrimLeft(s, "/")).Str(n.Normalized(it))
				changed = true
			}
		}
		if !changed {
			return cfg
		}
		return tree.NewSeq(items, n.Normalized(cfg))
	},
}

// filesMaxSize is Files#max_size: the metadata max_size with feature flag
// increase_ci_cache_key_files_limit, else 2.
func filesMaxSize(n *entry.Node) int {
	m, ok := n.Opt("max_size").(int)
	if !ok || !n.FeatureFlag("increase_ci_cache_key_files_limit") {
		return filesDefaultMaxSize
	}
	return m
}
