// Behaviour derived from the oracle recordings testdata/compat/keywords/ee-dast-*.txtar
// (EE v19.7.0), not from GitLab source.

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// DastConfiguration is a job's EE `dast_configuration:`: a hash of an optional
// site_profile and scanner_profile, both strings (ee-dast-* fixtures). Its
// value is its config as written (ee-dast-profiles-null keeps the nulls).
var DastConfiguration = &entry.Def{
	Name: "DastConfiguration",
	Kind: entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("site_profile", "scanner_profile")),
		entry.Validates("site_profile", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("scanner_profile", entry.Type(entry.ClassString)).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node { return n.Config() },
}
