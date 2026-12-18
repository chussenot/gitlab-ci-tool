// Upstream: lib/gitlab/ci/config.rb

package render

import (
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// ErrUnrepresentable is wrapped by every error MergedYAML and MergedJSON
// return for a value that has no faithful rendering.
var ErrUnrepresentable = errUnrepresentable

// MergedYAML renders root as GitLab's merged_yaml: the text of
// config.deep_stringify_keys.to_yaml, byte for byte, as the profile's Ruby
// dumps it (Psych 5.1.2 on Ruby 3.3, 5.2.2 on 3.4, over libyaml 0.2.5). root
// is the merged tree, after stage 5.
//
// It returns an error wrapping ErrUnrepresentable for a value Ruby cannot
// dump in a way this renderer reproduces: an unresolved !reference or
// template node, a collection used as a hash key, or a string that is not
// valid UTF-8. Nothing is approximated.
func MergedYAML(root *tree.Node, prof gitlabversion.Profile) (string, error) {
	if root == nil {
		return "", ErrUnrepresentable
	}
	n, err := lower(root, prof.RubyAtLeast("3.4"))
	if err != nil {
		return "", err
	}
	return emitDocument(n), nil
}
