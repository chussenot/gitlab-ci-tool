package gitlabversion

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Names of the GitLab application settings a Profile can override with
// WithSetting. They are the column names of GitLab's application_settings.
const (
	SettingMaxYAMLSizeBytes       = "max_yaml_size_bytes"
	SettingMaxYAMLDepth           = "max_yaml_depth"
	SettingCIMaxIncludes          = "ci_max_includes"
	SettingCIMaxTotalYAMLSizeByte = "ci_max_total_yaml_size_bytes"
	SettingCIMaxCachesPerJob      = "ci_max_caches_per_job"
	// SettingRuby is not an application setting: it selects the Ruby the
	// instance runs, one of Pin.Rubies (ADR-0011).
	SettingRuby = "ruby"
)

// Profile holds the limits, settings and feature-flag defaults of the pinned
// GitLab release. Values are those of a fresh self-managed instance; GitLab.com
// overrides are applied with WithSetting and WithFeatureFlag. Source file:line
// for every value is at the pin (gitlab-pin.yaml) in the comments below.
//
// A Profile is a value: With* methods return a modified copy.
type Profile struct {
	// MaxYAMLSizeBytes is application setting max_yaml_size_bytes: the largest
	// single YAML document, and the base of the interpolation budget.
	// app/models/application_setting_implementation.rb:168 (2.megabytes);
	// enforced lib/gitlab/config/loader/yaml.rb:88,94.
	MaxYAMLSizeBytes int64
	// MaxYAMLDepth is max_yaml_depth. application_setting_implementation.rb:169;
	// enforced lib/gitlab/config/loader/yaml.rb:95. The root container counts as 1.
	MaxYAMLDepth int
	// MaxIncludes is ci_max_includes: includes over the whole tree, duplicates
	// counted. application_setting_implementation.rb:333;
	// enforced lib/gitlab/ci/config/external/context.rb:69, mapper/verifier.rb.
	MaxIncludes int
	// MaxTotalYAMLSizeBytes is ci_max_total_yaml_size_bytes.
	// application_setting_implementation.rb:60 (314572800 = 2 MiB * 150);
	// enforced lib/gitlab/ci/config/external/context.rb:70-71, mapper/verifier.rb:70.
	MaxTotalYAMLSizeBytes int64
	// MaxCachesPerJob is ci_max_caches_per_job: the most items a job's `cache:`
	// array may have. application_setting_implementation.rb:334;
	// enforced lib/gitlab/ci/config/entry/caches.rb:16-18.
	MaxCachesPerJob int

	// MaxExtendsNesting is the deepest extends ancestry; a constant, not a
	// setting. lib/gitlab/ci/config/extendable/entry.rb:14,96 (MAX_NESTING_LEVELS).
	MaxExtendsNesting int
	// MaxWarnings caps the warnings reported by lint/validation; a constant.
	// lib/gitlab/ci/warnings.rb:4 (MAX_LIMIT), used lib/gitlab/ci/lint.rb:141,154,169.
	MaxWarnings int
	// MaxInterpolationBlocks caps `$[[ ]]` blocks per file; a constant.
	// lib/gitlab/ci/config/interpolation/template.rb:10 (MAX_BLOCKS).
	MaxInterpolationBlocks int
	// InterpolationSizeFactor times MaxYAMLSizeBytes is the interpolated-config
	// budget; enforced only with feature flag ci_limit_interpolated_config_size.
	// lib/gitlab/ci/config/interpolation/size_tracker.rb:8,46.
	InterpolationSizeFactor int
	// MaxSpecInputs caps spec:inputs; enforced only with feature flag
	// ci_limit_spec_inputs_count. lib/gitlab/ci/config/header/inputs.rb:10,16.
	MaxSpecInputs int

	// Ruby is the Ruby version the instance runs, one of Current.Rubies:
	// by default the first, the released omnibus image's (ADR-0011). What
	// changed between Ruby versions (Hash#inspect, Psych's scalar rules,
	// Kernel#Float) follows it; read it through RubyAtLeast. "" is the
	// default.
	Ruby string

	// FeatureFlags holds the default of every flag the config code reads, keyed
	// by flag name. Read it through FeatureFlag, never write it directly.
	FeatureFlags map[string]bool
}

// defaultFlags lists every Feature.enabled? / FeatureFlags.enabled? the
// configuration code consults at the pin, with config/feature_flags/<type>/<name>.yml
// default_enabled and the reading site.
var defaultFlags = map[string]bool{
	"ci_inputs_default_interpolation":             false, // beta; interpolation/interpolator.rb:110
	"ci_spec_include_own_context":                 true,  // beta; external/file/base.rb:161
	"ci_cache_project_includes":                   false, // ops; external/file/project.rb:161
	"ci_cache_component_includes":                 false, // ops; components/instance_path.rb:271
	"ci_config_local_file_verbose_logging":        false, // ops; external/file/local.rb:187 (logging only)
	"ci_config_fetch_timeout_override":            false, // ops; config.rb:306
	"ci_config_duration_validator_parse_once":     false, // gitlab_com_derisk; gitlab/config/entry/validators.rb:176
	"ci_config_skip_unneeded_composed_validation": false, // gitlab_com_derisk; config.rb:69, gitlab/config/entry/validatable.rb:29
	"ci_limit_spec_inputs_count":                  false, // gitlab_com_derisk; config/header/inputs.rb:16
	"ci_validate_spec_input_rules":                false, // gitlab_com_derisk; config/header/inputs.rb:43
	"ci_default_timeout_inheritance":              false, // gitlab_com_derisk; config/entry/job.rb:224
	"ci_limit_interpolated_config_size":           false, // gitlab_com_derisk; interpolation/template.rb:138
	"ci_pipeline_input_value_size_limit":          false, // gitlab_com_derisk; pipeline/chain/validate/config.rb:27
	"increase_ci_cache_key_files_limit":           false, // beta; config/entry/files.rb:44
	"ci_parallel_matrix_value_alias":              false, // beta; config/entry/product/variables.rb:27
	"ci_check_limits_during_job_normalization":    false, // beta; config.rb:298
	"required_pipelines":                          false, // EE; default from the stamp of every recording in testdata/compat
	"dependency_firewall_native_enablement_proxy": false, // EE; default from the stamp of every recording in testdata/compat
}

// DefaultProfile returns the defaults of the pinned release.
func DefaultProfile() Profile {
	return Profile{
		MaxYAMLSizeBytes:        2 * 1024 * 1024,
		MaxYAMLDepth:            100,
		MaxIncludes:             150,
		MaxTotalYAMLSizeBytes:   314572800,
		MaxCachesPerJob:         4,
		MaxExtendsNesting:       10,
		MaxWarnings:             25,
		MaxInterpolationBlocks:  10000,
		InterpolationSizeFactor: 10,
		MaxSpecInputs:           500,
		Ruby:                    Current.Rubies[0],
		FeatureFlags:            maps.Clone(defaultFlags),
	}
}

// UnknownSettingError reports a setting name WithSetting does not know.
type UnknownSettingError struct{ Name string }

func (e *UnknownSettingError) Error() string {
	return fmt.Sprintf("unknown setting %q (known: %s, %s, %s, %s, %s, %s)", e.Name,
		SettingMaxYAMLSizeBytes, SettingMaxYAMLDepth, SettingCIMaxIncludes, SettingCIMaxTotalYAMLSizeByte,
		SettingCIMaxCachesPerJob, SettingRuby)
}

// InvalidSettingError reports a value that is not a positive integer, or for
// SettingRuby not a Ruby of the pin.
type InvalidSettingError struct{ Name, Value string }

func (e *InvalidSettingError) Error() string {
	if e.Name == SettingRuby {
		return fmt.Sprintf("setting %s: %q is not a Ruby of the pin (%s)", e.Name, e.Value, strings.Join(Current.Rubies, ", "))
	}
	return fmt.Sprintf("setting %s: %q is not a positive integer", e.Name, e.Value)
}

// WithSetting returns a copy with the named application setting overridden. The
// value is a positive decimal integer (bytes for the size settings), or for
// SettingRuby one of Current.Rubies. It returns *UnknownSettingError or
// *InvalidSettingError, and leaves the receiver intact.
func (p Profile) WithSetting(name, value string) (Profile, error) {
	if name == SettingRuby {
		if !slices.Contains(Current.Rubies, value) {
			return p, &InvalidSettingError{Name: name, Value: value}
		}
		out := p.clone()
		out.Ruby = value
		return out, nil
	}
	switch name {
	case SettingMaxYAMLSizeBytes, SettingMaxYAMLDepth, SettingCIMaxIncludes, SettingCIMaxTotalYAMLSizeByte,
		SettingCIMaxCachesPerJob:
	default:
		return p, &UnknownSettingError{Name: name}
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n <= 0 {
		return p, &InvalidSettingError{Name: name, Value: value}
	}
	out := p.clone()
	switch name {
	case SettingMaxYAMLSizeBytes:
		out.MaxYAMLSizeBytes = n
	case SettingMaxYAMLDepth:
		if n > int64(int(^uint(0)>>1)) {
			return p, &InvalidSettingError{Name: name, Value: value}
		}
		out.MaxYAMLDepth = int(n)
	case SettingCIMaxIncludes:
		if n > int64(int(^uint(0)>>1)) {
			return p, &InvalidSettingError{Name: name, Value: value}
		}
		out.MaxIncludes = int(n)
	case SettingCIMaxTotalYAMLSizeByte:
		out.MaxTotalYAMLSizeBytes = n
	case SettingCIMaxCachesPerJob:
		if n > int64(int(^uint(0)>>1)) {
			return p, &InvalidSettingError{Name: name, Value: value}
		}
		out.MaxCachesPerJob = int(n)
	}
	return out, nil
}

// WithFeatureFlag returns a copy with the flag set. Any name is accepted: a flag
// the engine never reads has no effect.
func (p Profile) WithFeatureFlag(name string, on bool) Profile {
	out := p.clone()
	out.FeatureFlags[name] = on
	return out
}

// FeatureFlag reports whether the flag is on; an unknown flag is off.
func (p Profile) FeatureFlag(name string) bool { return p.FeatureFlags[name] }

// MaxInterpolatedBytes is the interpolated-config budget: InterpolationSizeFactor
// times MaxYAMLSizeBytes.
func (p Profile) MaxInterpolatedBytes() int64 {
	return int64(p.InterpolationSizeFactor) * p.MaxYAMLSizeBytes
}

// RubyAtLeast reports whether the profile's Ruby is version (major.minor,
// e.g. "3.4") or later. The empty Ruby is the default one.
func (p Profile) RubyAtLeast(version string) bool {
	r := p.Ruby
	if r == "" {
		r = Current.Rubies[0]
	}
	have, want := rubyMinor(r), rubyMinor(version)
	return have[0] > want[0] || have[0] == want[0] && have[1] >= want[1]
}

func rubyMinor(v string) [2]int {
	f := strings.Split(v, ".")
	var out [2]int
	for i := 0; i < 2 && i < len(f); i++ {
		out[i], _ = strconv.Atoi(f[i])
	}
	return out
}

func (p Profile) clone() Profile {
	p.FeatureFlags = maps.Clone(p.FeatureFlags)
	return p
}
