package evalctx

import (
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
)

func TestNewUsesDefaultProfile(t *testing.T) {
	c := New()
	if got, want := c.Profile.MaxIncludes, gitlabversion.DefaultProfile().MaxIncludes; got != want {
		t.Errorf("MaxIncludes = %d, want %d", got, want)
	}
	if len(c.Variables) != 0 || c.Project != "" || c.Ref != "" || c.SHA != "" {
		t.Errorf("New() = %+v, want empty project data", c)
	}
}

func TestParse(t *testing.T) {
	c, err := Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1",
		"variables": [{"key": "A", "value": "Ab+/Cd9_@:.~-=", "masked": true}, {"key": "F", "value": "x", "file": true}],
		"project": {"full_path": "g/p", "sha": "abc"}, "changed_paths": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Variables) != 2 || !c.Variables[0].Masked || !c.Variables[1].File || c.Project != "g/p" || c.SHA != "abc" {
		t.Errorf("Parse = %+v", c)
	}
	if c.ChangedPaths == nil || len(c.ChangedPaths) != 0 || c.ServerFQDN != DefaultServerFQDN {
		t.Errorf("changed paths %#v, server %q: want empty, known; default server", c.ChangedPaths, c.ServerFQDN)
	}
	c, err = Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "changed_paths": null}`))
	if err != nil || c.ChangedPaths != nil {
		t.Errorf("null changed paths: %#v, %v", c.ChangedPaths, err)
	}
	for _, bad := range []string{`{"schema": "gitlab-ci-tool/context/v1", "variabels": []}`, `{"schema": "v2"}`, `{}`, `[`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A"}]}`,
		// Ci::Maskable::REGEX: 8 characters at least, of its alphabet.
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "1234567", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "12345678 ", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "pässwörd1", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "12345678%", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "12345678\n", "masked": true}]}`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse(%s) succeeded", bad)
		}
	}
}
