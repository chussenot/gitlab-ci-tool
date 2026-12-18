// Behaviour derived from the oracle recordings testdata/compat/keywords/identity-*.txtar
// and kw-identity-*.txtar (EE v19.7.0), not from GitLab source.

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// identityValue is the only value the recordings show accepted.
const identityValue = "google_cloud"

// Identity is a job's EE `identity:`: a string that must be google_cloud
// (identity-unknown-value-invalid, identity-array-*, kw-identity-hash-invalid).
// That the value is then refused on a self-managed instance is a logical
// error (internal/logic, identity-google-cloud-not-saas).
var Identity = &entry.Def{
	Name: "Identity",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassString),
			entry.Inclusion(identityValue).WithMessage("should be one of: "+identityValue)),
	},
}
