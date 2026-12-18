// Upstream: lib/gitlab/ci/config/entry/id_token.rb
// Upstream: lib/gitlab/config/entry/composable_hash.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// IDToken is Entry::IdToken, one JWT of `id_tokens:`: {aud, target_audience}.
var IDToken = &entry.Def{
	Name:     "IdToken",
	Upstream: "lib/gitlab/ci/config/entry/id_token.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.RequiredKeys("aud"), entry.AllowedKeys("aud", "target_audience")),
		entry.Validates("aud", entry.ArrayOfStringsOrString()),
		entry.Validates("target_audience", entry.Type(entry.ClassString), entry.Length(entry.LengthOpts{Min: 1, Max: 255})).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), true, kv{"aud", n.Attr("aud")}, kv{"target_audience", n.Attr("target_audience")})
	},
}

// IDTokens is the ComposableHash a job declares for `id_tokens:`, with
// IDToken as its composable class.
var IDTokens = &entry.Def{
	Name:     "ComposableHash",
	Upstream: "lib/gitlab/config/entry/composable_hash.rb",
	Kind:     entry.ComposableHash,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return IDToken },
}
