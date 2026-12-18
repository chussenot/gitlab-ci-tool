// Upstream: lib/gitlab/ci/config/entry/ports.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Ports is Entry::Ports, an image's or service's `ports:` (refused by
// Imageable unless the metadata with_image_ports is set).
var Ports = &entry.Def{
	Name:     "Ports",
	Upstream: "lib/gitlab/ci/config/entry/ports.rb",
	Kind:     entry.ComposableArray,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassArray)),
		entry.Validates("config", entry.PortNamePresentAndUnique()),
		entry.Validates("config", entry.PortUnique()),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Port },
}
