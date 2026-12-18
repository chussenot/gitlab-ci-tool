// Upstream: lib/gitlab/ci/config/entry/artifacts.rb
// Upstream: app/models/ci/job_artifact.rb

package keyword

import (
	"regexp"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

var (
	artifactsAllowedKeys = []string{"name", "untracked", "paths", "reports", "when", "expire_in", "expose_as", "exclude", "public", "access"}
	// artifactsExposeAsRE is Artifacts::EXPOSE_AS_REGEX.
	artifactsExposeAsRE = regexp.MustCompile(`\A\w[-\w ]*\z`)
	// artifactsExposedPathRE is Ci::JobArtifact::EXPOSED_PATH_REGEX.
	artifactsExposedPathRE = regexp.MustCompile(`\A[^*]*\z`)
)

// artifactsMaxExposedAsLength is Ci::JobArtifact::MAX_EXPOSED_AS_LENGTH.
const artifactsMaxExposedAsLength = 100

// Artifacts is Entry::Artifacts, `artifacts:` in `default:` and in a job.
// Its value is its config without nulls, `reports` replaced by the Reports
// value. GitLab writes that value back into the config (bead gct-auo.1); this
// class does not.
var Artifacts = &entry.Def{
	Name:     "Artifacts",
	Upstream: "lib/gitlab/ci/config/entry/artifacts.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.AllowedKeys(artifactsAllowedKeys...)),
		entry.Validates("paths", entry.Presence()).If(exposeAsPresent),
		entry.Validates("config", entry.MutuallyExclusiveKeys("access", "public")),
		entry.Validates("name", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("public", entry.Boolean()).AllowNil(),
		entry.Validates("untracked", entry.Boolean()).AllowNil(),
		entry.Validates("paths", entry.ArrayOfStrings()).AllowNil(),
		entry.Validates("paths", entry.ArrayOfStringsMatching(artifactsExposedPathRE).
			WithMessage("can't contain '*' when used with 'expose_as'")).AllowNil().If(exposeAsPresent),
		entry.Validates("expose_as", entry.Type(entry.ClassString),
			entry.Length(entry.LengthOpts{Max: artifactsMaxExposedAsLength})).AllowNil().If(exposeAsPresent),
		entry.Validates("expose_as", entry.Format(artifactsExposeAsRE).
			WithMessage("can contain only letters, digits, '-', '_' and spaces")).AllowNil().If(exposeAsPresent),
		entry.Validates("exclude", entry.ArrayOfStrings()).AllowNil(),
		entry.Validates("reports", entry.Type(entry.ClassHash)).AllowNil(),
		entry.Validates("when", entry.Type(entry.ClassString),
			entry.Inclusion("on_success", "on_failure", "always").
				WithMessage("should be one of: on_success, on_failure, always")).AllowNil(),
		entry.Validates("expire_in", entry.Duration(entry.DurationOpts{Parser: true})).AllowNil(),
		entry.Validates("access", entry.Type(entry.ClassString),
			entry.Inclusion("none", "developer", "maintainer", "all").
				WithMessage("should be one of: none, developer, maintainer, all")).AllowNil(),
	},
	Children: []entry.Child{{Key: "reports", Def: Reports}},
	Value: func(n *entry.Node) *tree.Node {
		return assetCompact(n, map[string]*tree.Node{"reports": n.ChildValue("reports")})
	},
}

// exposeAsPresent is Artifacts#expose_as_present?.
func exposeAsPresent(n *entry.Node) bool { return !assetNil(assetGet(n.Config(), "expose_as")) }
