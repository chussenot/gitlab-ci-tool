package gitlabversion

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestEmbeddedPinMatchesRoot(t *testing.T) {
	root, err := os.ReadFile("../../gitlab-pin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(root) != pinYAML {
		t.Fatal("internal/gitlabversion/gitlab-pin.yaml differs from gitlab-pin.yaml; run `go generate ./internal/gitlabversion`")
	}
}

func TestCurrentPin(t *testing.T) {
	p := Current
	if p.Version == "" || p.Tag == "" || p.Edition == "" || len(p.Rubies) != 2 || len(p.Commit) != 40 {
		t.Fatalf("incomplete pin: %+v", p)
	}
	if p.ShortCommit() != p.Commit[:12] {
		t.Errorf("ShortCommit = %q", p.ShortCommit())
	}
	want := p.Version + "-" + p.Edition + " (" + p.Commit[:12] + ")"
	if p.String() != want {
		t.Errorf("String = %q, want %q", p.String(), want)
	}
}

func TestParsePin(t *testing.T) {
	good := "# c\nversion: \"1.2.3\"\ntag: v1.2.3-ce # note\ncommit: abc\nedition: ce\nruby: '3.3 3.4'\n"
	p, err := parsePin(good)
	if err != nil || !reflect.DeepEqual(p, Pin{"1.2.3", "v1.2.3-ce", "abc", "ce", []string{"3.3", "3.4"}}) {
		t.Fatalf("parsePin = %+v, %v", p, err)
	}
	if got := (Pin{Commit: "abc"}).ShortCommit(); got != "abc" {
		t.Errorf("short ShortCommit = %q", got)
	}
	for _, bad := range []string{"version 1\n", "version: 1\n"} {
		if _, err := parsePin(bad); err == nil {
			t.Errorf("parsePin(%q) succeeded, want error", bad)
		}
	}
}

func TestMustParsePinPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("want panic")
		}
	}()
	mustParsePin("nonsense")
}

func TestDefaultProfile(t *testing.T) {
	p := DefaultProfile()
	checks := []struct {
		name      string
		got, want int64
	}{
		{"MaxYAMLSizeBytes", p.MaxYAMLSizeBytes, 2097152},
		{"MaxYAMLDepth", int64(p.MaxYAMLDepth), 100},
		{"MaxIncludes", int64(p.MaxIncludes), 150},
		{"MaxTotalYAMLSizeBytes", p.MaxTotalYAMLSizeBytes, 314572800},
		{"MaxCachesPerJob", int64(p.MaxCachesPerJob), 4},
		{"MaxExtendsNesting", int64(p.MaxExtendsNesting), 10},
		{"MaxWarnings", int64(p.MaxWarnings), 25},
		{"MaxInterpolationBlocks", int64(p.MaxInterpolationBlocks), 10000},
		{"MaxInterpolatedBytes", p.MaxInterpolatedBytes(), 20971520},
		{"MaxSpecInputs", int64(p.MaxSpecInputs), 500},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	if p.MaxTotalYAMLSizeBytes != p.MaxYAMLSizeBytes*int64(p.MaxIncludes) {
		t.Error("total size should be max size * max includes")
	}
	if !p.FeatureFlag("ci_spec_include_own_context") {
		t.Error("ci_spec_include_own_context should default on")
	}
	if p.FeatureFlag("ci_limit_interpolated_config_size") || p.FeatureFlag("no_such_flag") {
		t.Error("derisk and unknown flags should default off")
	}
}

func TestWithSetting(t *testing.T) {
	base := DefaultProfile()
	cases := []struct {
		name, value string
		check       func(Profile) bool
	}{
		{SettingMaxYAMLSizeBytes, "1024", func(p Profile) bool { return p.MaxYAMLSizeBytes == 1024 }},
		{SettingMaxYAMLDepth, "7", func(p Profile) bool { return p.MaxYAMLDepth == 7 }},
		{SettingCIMaxIncludes, "3", func(p Profile) bool { return p.MaxIncludes == 3 }},
		{SettingCIMaxTotalYAMLSizeByte, "99", func(p Profile) bool { return p.MaxTotalYAMLSizeBytes == 99 }},
		{SettingCIMaxCachesPerJob, "2", func(p Profile) bool { return p.MaxCachesPerJob == 2 }},
	}
	for _, c := range cases {
		got, err := base.WithSetting(c.name, c.value)
		if err != nil || !c.check(got) {
			t.Errorf("WithSetting(%s,%s) = %+v, %v", c.name, c.value, got, err)
		}
	}
	if base.MaxIncludes != 150 {
		t.Error("receiver was mutated")
	}
}

func TestWithSettingErrors(t *testing.T) {
	base := DefaultProfile()
	_, err := base.WithSetting("ci_max_pipelines", "1")
	var unk *UnknownSettingError
	if !errors.As(err, &unk) || unk.Name != "ci_max_pipelines" || err.Error() == "" {
		t.Errorf("unknown setting: err = %v", err)
	}
	for _, v := range []string{"", "abc", "0", "-5", "1.5", "99999999999999999999999"} {
		_, err := base.WithSetting(SettingCIMaxIncludes, v)
		var inv *InvalidSettingError
		if !errors.As(err, &inv) || inv.Value != v || err.Error() == "" {
			t.Errorf("WithSetting(%q): err = %v, want InvalidSettingError", v, err)
		}
	}
}

func TestWithFeatureFlag(t *testing.T) {
	base := DefaultProfile()
	on := base.WithFeatureFlag("ci_limit_interpolated_config_size", true)
	if !on.FeatureFlag("ci_limit_interpolated_config_size") {
		t.Error("flag not set")
	}
	if base.FeatureFlag("ci_limit_interpolated_config_size") {
		t.Error("receiver was mutated")
	}
	if !on.WithFeatureFlag("custom", true).FeatureFlag("custom") {
		t.Error("custom flag not set")
	}
}

// The Ruby is a setting of the profile (ADR-0011): the pin's first by default,
// any other of the pin selectable, nothing else.
func TestProfileRuby(t *testing.T) {
	p := DefaultProfile()
	if p.Ruby != Current.Rubies[0] || p.Ruby != "3.3.14" || p.RubyAtLeast("3.4") || !p.RubyAtLeast("3.3") {
		t.Fatalf("default Ruby %q", p.Ruby)
	}
	if (Profile{}).RubyAtLeast("3.4") {
		t.Error("the zero profile is not the default Ruby")
	}
	q, err := p.WithSetting(SettingRuby, "3.4.13")
	if err != nil || q.Ruby != "3.4.13" || !q.RubyAtLeast("3.4") || q.RubyAtLeast("3.5") || !q.RubyAtLeast("2.7") || p.Ruby != "3.3.14" {
		t.Fatalf("WithSetting ruby 3.4.13 = %q, %v", q.Ruby, err)
	}
	var inv *InvalidSettingError
	if _, err := p.WithSetting(SettingRuby, "3.3.6"); !errors.As(err, &inv) || err.Error() != `setting ruby: "3.3.6" is not a Ruby of the pin (3.3.14, 3.4.13)` {
		t.Errorf("ruby 3.3.6: %v", err)
	}
}
