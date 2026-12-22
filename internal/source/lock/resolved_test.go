package lock

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
)

// TestParseResolved: a hand-edited resolved field that is malformed, or
// contradicts the entry's request, makes the lockfile unreadable.
func TestParseResolved(t *testing.T) {
	remote, file, tree := Remote("https://example.com/ci.yml"), ProjectFile("Group/Lib", "v1", "a.yml"), ProjectTree("Group/Lib", "v1")
	comp, tpl := Component("gitlab.com/g/p/c@main"), Template("Jobs/SAST.gitlab-ci.yml")
	good := map[Type]*Entry{
		TypeRemote:      found(remote, "", map[string]string{"url": remote.URL}),
		TypeProjectFile: found(file, "", map[string]string{"project": "Group/Lib", "sha": sha, "file": "a.yml"}),
		TypeProjectTree: found(tree, "", map[string]string{"project": "Group/Lib", "sha": strings.Repeat("a", 64)}),
		TypeComponent: found(comp, "", map[string]string{"project": "Moved/p", "sha": sha, "path": "templates/c/template.yml",
			"name": "c", "version": "", "reference": "main", "step": "ref"}),
		TypeTemplate: found(tpl, "", map[string]string{"name": tpl.Name, "path": "templates/Jobs/SAST.gitlab-ci.yml", "gitlab_version": pin().Version}),
	}
	parse := func(e *Entry) error {
		_, err := Parse((&File{Tool: "test", GitLab: pin(), GeneratedAt: t0, Entries: []*Entry{e}}).Marshal())
		return err
	}
	for typ, e := range good {
		if err := parse(e); err != nil {
			t.Errorf("%s: %v", typ, err)
		}
	}
	for _, tc := range []struct {
		typ   Type
		field string
		value string
	}{
		{TypeRemote, "url", "https://example.com/other.yml"},
		{TypeProjectFile, "project", "group/other"},
		{TypeProjectFile, "sha", "main"},
		{TypeProjectFile, "sha", strings.ToUpper(strings.Repeat("a", 40))},
		{TypeProjectFile, "file", "b.yml"},
		{TypeProjectTree, "project", ""},
		{TypeProjectTree, "sha", sha[:39]},
		{TypeComponent, "project", "p"},
		{TypeComponent, "project", "g/p\nx"},
		{TypeComponent, "sha", ""},
		{TypeComponent, "path", "templates/d.yml"},
		{TypeComponent, "name", "d"},
		{TypeComponent, "version", "1.0.0"}, // only a catalog version has one
		{TypeComponent, "reference", sha},   // would silence LINT010
		{TypeComponent, "step", "tag"},
		{TypeTemplate, "name", "Jobs/Build.gitlab-ci.yml"},
		{TypeTemplate, "path", "templates/Jobs/Build.gitlab-ci.yml"},
		{TypeTemplate, "gitlab_version", "18.0.0"},
	} {
		e := *good[tc.typ]
		e.Resolved = maps.Clone(e.Resolved)
		e.Resolved[tc.field] = tc.value
		if err := parse(&e); err == nil || !strings.Contains(err.Error(), "resolved."+tc.field) || !strings.Contains(err.Error(), e.Key) {
			t.Errorf("%s %s = %q: %v, want an error naming the entry and the field", tc.typ, tc.field, tc.value, err)
		}
	}
	catalog := *good[TypeComponent]
	catalog.Resolved = maps.Clone(catalog.Resolved)
	catalog.Resolved["step"] = "catalog"
	for version, ok := range map[string]bool{"1.0.0": true, "v1.2.3-rc.1": true, "main": false} {
		catalog.Resolved["version"] = version
		if err := parse(&catalog); (err == nil) != ok {
			t.Errorf("catalog version %q: %v", version, err)
		}
	}
}

// TestSessionResolvedChecked: lock never writes an entry Parse refuses.
func TestSessionResolvedChecked(t *testing.T) {
	req := ProjectFile("g/p", "v1", "a.yml")
	s := &Session{Dir: t.TempDir(), Resolver: &fakeResolver{answers: map[string]*Resolution{
		req.Key(): {Outcome: Found, Resolved: map[string]string{"project": "g/p", "sha": "not-a-sha", "file": "a.yml"}},
	}}}
	_, _, err := s.Get(context.Background(), req)
	var le *Error
	if !errors.As(err, &le) || le.Code() != diag.SRCFetch || !strings.Contains(err.Error(), "resolved.sha") {
		t.Errorf("a malformed sha: %v, want SRC013", err)
	}
}
