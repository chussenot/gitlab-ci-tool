// Upstream: lib/gitlab/ci/config/entry/reports/coverage_report.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// CoverageReport is Entry::Reports::CoverageReport, `artifacts:reports:coverage_report`.
var CoverageReport = &entry.Def{
	Name:     "CoverageReport",
	Upstream: "lib/gitlab/ci/config/entry/reports/coverage_report.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.AllowedKeys("coverage_format", "path")),
		// with_options(presence: true) puts presence before each declaration's own check.
		entry.Validates("coverage_format", entry.Presence(), entry.Inclusion("cobertura", "jacoco").
			WithMessage("must be one of supported formats: cobertura, jacoco.")),
		entry.Validates("path", entry.Presence(), entry.Type(entry.ClassString)),
	},
}
