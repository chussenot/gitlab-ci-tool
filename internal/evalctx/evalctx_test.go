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
