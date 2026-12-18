// Upstream: lib/gitlab/ci/config/entry/image.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// Image is Entry::Image, `image:` at the top level, in `default:` and in a
// job: a name, or a mapping of Imageable's keys. Its value is always a
// mapping ({name: ...} for the string form).
var Image = &entry.Def{
	Name:                     "Image",
	Upstream:                 "lib/gitlab/ci/config/entry/image.rb",
	Kind:                     entry.Configurable,
	SkipConfigHashValidation: skipConfigHash,
	Validations: append(imageableValidations(),
		entry.Validates("config", entry.AllowedKeys(imageableAllowedKeys...)),
	),
	Children: imageableChildren(),
	Attrs:    imageableAttrs(),
	Value:    imageableValue,
}
