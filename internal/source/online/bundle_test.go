package online

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

const (
	gqlBundle = `{"data":{"ciCatalogBundledResource":{"fullPath":"group/lib"}}}`
	// The GitLab-maintained resource, with the bundled components flag off
	// (never set, so not listed), then on.
	gqlMaintained   = `{"data":{"ciCatalogResource":{"verificationLevel":"GITLAB_MAINTAINED"},"metadata":{"featureFlags":[]}}}`
	gqlMaintainedOn = `{"data":{"ciCatalogResource":{"verificationLevel":"GITLAB_MAINTAINED"},"metadata":{"featureFlags":[{"name":"ci_catalog_bundled_components","enabled":true}]}}}`
)

// bundlePage answers bundleVersionsQuery with one version a page.
func (f *fakeGitLab) bundlePage(vars map[string]any) string {
	i := 0
	if after, ok := vars["after"].(string); ok {
		i, _ = strconv.Atoi(after)
	}
	versions := f.bundleVersions
	if name, ok := vars["name"].(string); ok {
		versions = nil
		for _, v := range f.bundleVersions {
			if strings.TrimPrefix(v, "v") == strings.TrimPrefix(name, "v") {
				versions = append(versions, v)
			}
		}
	}
	nodes := ""
	if i < len(versions) {
		nodes = fmt.Sprintf(`{"name":%q}`, versions[i])
	}
	return fmt.Sprintf(`{"data":{"ciCatalogBundledResource":{"versions":{"nodes":[%s],"pageInfo":{"hasNextPage":%t,"endCursor":"%d"}}}}}`, nodes, i+1 < len(versions), i+1)
}

// bundleRoute is the bundled components API's route and answer for
// group/lib's component build, at the commit sha2.
func bundleRoute(semver string, format int, files map[string]string) (route, answer string) {
	doc, _ := json.Marshal(map[string]any{"format_version": format, "name": "build", "version": semver, "sha": sha2,
		"entry_path": "templates/build.yml", "files": files})
	out, _ := json.Marshal(map[string]string{"content": string(doc), "file_sha256": strings.TrimPrefix(lock.Digest(doc), "sha256:")})
	q := url.Values{"server_fqdn": {fqdn}, "full_path": {"group/lib"}, "semver": {semver}, "name": {"build"}}
	return "GET /api/v4/ci/catalog/bundled_components/component?" + q.Encode(), string(out)
}

const bundledBuild = "build: {script: bundled}\n"

func TestBundledComponent(t *testing.T) {
	routes := map[string]string{ // no project: a hit needs none
		"GET /api/v4/projects/group%2Fother": `{"id":9,"path_with_namespace":"group/other"}`,
	}
	one := map[string]string{"templates/build.yml": bundledBuild}
	add := func(semver string, format int, files map[string]string) {
		k, v := bundleRoute(semver, format, files)
		routes[k] = v
	}
	add("v2.0.0", 1, one)
	add("1.10.0", 1, one)
	add("1.2.0", 1, one)
	add("0.3.0", 2, one)
	add("0.2.0", 1, map[string]string{"templates/build.yml": "include: a.yml\n", "a.yml": "a: {script: x}\n"})
	f, s := newFake(t, routes)
	f.bundle = gqlBundle
	f.bundleVersions = []string{"3.0.0-rc.1", "v2.0.0", "1.10.0", "1.2.0", "0.9.0", "0.3.0", "0.2.0"}

	at := func(ref string) lock.Request { return lock.Component("gitlab.example/group/lib/build@" + ref) }
	for ref, version := range map[string]string{
		"~latest": "v2.0.0", "1": "1.10.0", "1.2": "1.2.0", "1.2.0": "1.2.0", "v1.2.0": "1.2.0", "2.0.0": "v2.0.0", // the v is ignored
	} {
		res := resolve(t, s, at(ref))
		want := map[string]string{"project": "group/lib", "sha": sha2, "path": "templates/build.yml", "name": "build",
			"version": version, "reference": ref, "step": "bundle"}
		if res.Outcome != lock.Found || string(res.Content) != bundledBuild || fmt.Sprint(res.Resolved) != fmt.Sprint(want) {
			t.Errorf("@%s: %+v, want %v", ref, res, want)
		}
	}
	unresolved := func(ref, want string) {
		t.Helper()
		if res, err := s.Resolve(context.Background(), at(ref)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("@%s: %+v, %v; want an error with %q", ref, res, err, want)
		}
	}
	unresolved("0.9.0", "does not serve")             // listed, but the API gives no content
	unresolved("0.3.0", "bundle format")              // a format the pin does not read
	unresolved("0.2.0", "includes a.yml")             // its local include is only in the project
	unresolved("main", "does not exist or the token") // no bundled version: the project decides
	unresolved("3", "does not exist or the token")

	// With the project readable, a bundled local include is the project's
	// file at the bundle's commit; one that differs is refused.
	routes["GET /api/v4/projects/group%2Flib"] = project7
	routes["GET /api/v4/projects/7/repository/commits/"+sha2] = `{"id":"` + sha2 + `"}`
	routes["GET /api/v4/projects/7/repository/files/a.yml/raw?ref="+sha2] = "a: {script: x}\n"
	if res := resolve(t, s, at("0.2.0")); res.Resolved["step"] != "bundle" || string(res.Content) != "include: a.yml\n" {
		t.Errorf("a bundle of two files: %+v", res)
	}
	routes["GET /api/v4/projects/7/repository/files/a.yml/raw?ref="+sha2] = "a: {script: y}\n"
	unresolved("0.2.0", "includes a.yml")

	// A certain miss falls through to the project.
	if res := resolve(t, s, at("3")); res.Failure == nil || res.Failure.Message != msgPartial {
		t.Errorf("@3: %+v", res)
	}
	k, _ := bundleRoute("1.2.0", 1, one)
	routes[k] = `{"content":"{}","file_sha256":"00"}`
	unresolved("1.2.0", "digest")
}

// TestHiddenBundle: GraphQL lists no bundle while the feature flag is off,
// though GitLab reads the bundles of GitLab-maintained resources all the same.
func TestHiddenBundle(t *testing.T) {
	k, v := bundleRoute("1.2.0", 1, map[string]string{"templates/build.yml": bundledBuild})
	routes := map[string]string{
		"GET /api/v4/projects/group%2Flib":               project7,
		"GET /api/v4/projects/7/repository/commits/main": `{"id":"` + sha1 + `"}`,
	}
	routes[k] = v
	for _, sha := range []string{sha1, fmt.Sprintf("%040d", 1), fmt.Sprintf("%040d", 2)} {
		routes["GET /api/v4/projects/7/repository/files/templates%2Fbuild.yml/raw?ref="+sha] = "build: {script: x}\n"
	}
	f, s := newFake(t, routes)
	f.graphql = catalog("1.2.0", "1.1.0")
	step := func(ref string) string {
		res, err := s.Resolve(context.Background(), lock.Component("gitlab.example/group/lib/build@"+ref))
		if err != nil {
			if !strings.Contains(err.Error(), "GitLab-maintained") {
				t.Errorf("@%s: %v", ref, err)
			}
			return "unresolved"
		}
		return res.Resolved["step"]
	}
	for _, tc := range []struct{ maintained, ref, want string }{
		{"", "1.2.0", "catalog"}, // not GitLab-maintained: never bundled
		{"", "~latest", "catalog"},
		{gqlMaintained, "1.2.0", "bundle"},
		{gqlMaintained, "1.1.0", "unresolved"},
		{gqlMaintained, "~latest", "unresolved"},
		{gqlMaintained, "1", "unresolved"},
		{gqlMaintained, "main", "ref"}, // no semver: no bundled version
		{gqlMaintainedOn, "1.2.0", "catalog"},
		{gqlMaintainedOn, "~latest", "catalog"},
		{`{"data":{"ciCatalogResource":{"verificationLevel":"GITLAB_MAINTAINED"},"metadata":null}}`, "1", "unresolved"},
	} {
		f.maintained = tc.maintained
		if got := step(tc.ref); got != tc.want {
			t.Errorf("maintained %q @%s: %s, want %s", tc.maintained, tc.ref, got, tc.want)
		}
	}
}
