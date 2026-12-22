package online

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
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
		{gqlMaintained, "~latest", "unresolved"}, // the project is not known to be public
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

const (
	bundleListPath = "/api/v4/ci/catalog/bundled_components"
	publicLib      = `{"id":7,"path_with_namespace":"Group/Lib","visibility":"public"}`
)

// bundleListPage answers the bundle list as recorded from GitLab 19.7.0-ee
// (tier 2, 2026-12-22): a JSON array ordered by row id, and in X-Next-Cursor
// the cursor of the next page, no header on the last one.
func (f *fakeGitLab) bundleListPage(w http.ResponseWriter, r *http.Request) {
	f.listReads++
	if got := r.URL.Query().Get("per_page"); got != "100" {
		f.t.Errorf("bundle list: per_page %q", got)
	}
	from := 0
	if c := r.URL.Query().Get("cursor"); c != "" {
		var cursor struct {
			ID string `json:"id"`
		}
		data, err := base64.StdEncoding.DecodeString(c)
		if err == nil {
			err = json.Unmarshal(data, &cursor)
		}
		if err != nil {
			f.t.Errorf("bundle list: cursor %q: %v", c, err)
		}
		from, _ = strconv.Atoi(cursor.ID)
	}
	to := min(from+2, len(f.bundleList))
	if to < len(f.bundleList) {
		w.Header().Set("X-Next-Cursor", base64.StdEncoding.EncodeToString(fmt.Appendf(nil, `{"id":"%d","_kd":"n"}`, to)))
	}
	fmt.Fprintf(w, "[%s]", strings.Join(f.bundleList[from:to], ","))
}

// bundleRows are the list's rows of one project's versions; path is in
// lower case, as GitLab stores it.
func bundleRows(server, path string, versions ...string) []string {
	rows := []string{}
	for _, v := range versions {
		rows = append(rows, fmt.Sprintf(`{"server_fqdn":%q,"full_path":%q,"semver":%q,"name":"build","file_sha256":"%064d"}`, server, path, v, 0))
	}
	return rows
}

// newMaintained is an instance with its flag off, where Group/Lib is a public
// GitLab-maintained resource with the published versions of the catalog and
// the listed bundles. The bundles are at commit sha2, the catalog's versions
// at others.
func newMaintained(t *testing.T, published, listed []string) (*fakeGitLab, *Sources) {
	routes := map[string]string{"GET /api/v4/projects/group%2Flib": publicLib}
	for _, v := range listed {
		k, a := bundleRoute(v, 1, map[string]string{"templates/build.yml": bundledBuild})
		routes[k] = a
	}
	f, s := newFake(t, routes)
	f.graphql = catalog(published...)
	f.maintained = `{"data":{"ciCatalogResource":{"verificationLevel":"GITLAB_MAINTAINED"},"metadata":{"featureFlags":[{"name":"ci_catalog_bundled_components","enabled":false}]}}}`
	f.bundleList = bundleRows(fqdn, "group/lib", listed...)
	return f, s
}

// refused asserts that ref is not resolved, for the reason why.
func refused(t *testing.T, s *Sources, path, ref, why string) {
	t.Helper()
	res, err := s.Resolve(context.Background(), lock.Component(fqdn+"/"+path+"/build@"+ref))
	if err == nil || !strings.Contains(err.Error(), why) {
		t.Errorf("%s@%s: %+v, %v; want an error with %q", path, ref, res, err, why)
	}
}

// TestBundleList replays the states of the 2026-12-22 experiment (ADR-0013,
// "Bundle and catalog on the publishing instance"): want is the version
// GitLab answered, or, after "!", why lock cannot tell.
func TestBundleList(t *testing.T) {
	const none = "!lists no bundled version"
	clean := []string{"1.0.0", "v1.1.0", "2.0.0-rc.1", "v1.2.0", "1.2.1", "3.0.0"}
	mixed := []string{"1.1.0", "v1.2.0", "1.3.0-rc.1"} // published once maintained
	before := []string{"1.0.0", "2.0.0"}               // published before
	for _, tc := range []struct {
		state             string
		published, listed []string
		want              map[string]string
	}{
		{"every version published while maintained", clean, clean, map[string]string{
			"~latest": "3.0.0", "1": "1.2.1", "1.0": "1.0.0", "1.1": "v1.1.0", "1.2": "1.2.1", "3": "3.0.0",
			"2": none, "9": none}}, // 2 has only a prerelease
		{"nothing published since maintained", before, nil, map[string]string{"~latest": none, "1": none, "2": none}},
		{"a higher version published before", slices.Concat(before, mixed), mixed, map[string]string{
			"~latest": "!is v1.2.0, the catalog has 2.0.0", "1": "v1.2.0", "1.0": none, "1.3": none, "2": none}},
		{"the same, backfilled", slices.Concat(before, mixed), slices.Concat(mixed, before), map[string]string{
			"~latest": "2.0.0", "1": "v1.2.0", "2": "2.0.0"}},
		{"release 3.0.0 deleted", clean[:5], clean, map[string]string{"~latest": "3.0.0", "3": "3.0.0"}},
		{"v4.0.0 then 4.0.0", []string{"v4.0.0", "4.0.0"}, []string{"4.0.0"}, map[string]string{"~latest": "4.0.0", "4": "4.0.0"}},
		{"5.0.0 then v5.0.0", []string{"5.0.0", "v5.0.0"}, []string{"v5.0.0"}, map[string]string{"~latest": "v5.0.0", "5": "v5.0.0"}},
		{"renamed, then 1.2.0 published; the new path", []string{"1.0.0", "1.1.0", "1.2.0"}, []string{"1.2.0"}, map[string]string{
			"~latest": "1.2.0", "1.1": none}},
	} {
		t.Run(tc.state, func(t *testing.T) {
			_, s := newMaintained(t, tc.published, tc.listed)
			for ref, want := range tc.want {
				if why, ok := strings.CutPrefix(want, "!"); ok {
					refused(t, s, "group/lib", ref, why)
					continue
				}
				res := resolve(t, s, lock.Component(fqdn+"/group/lib/build@"+ref))
				if r := res.Resolved; res.Outcome != lock.Found || r["step"] != "bundle" || r["version"] != want || r["sha"] != sha2 ||
					r["reference"] != ref || string(res.Content) != bundledBuild {
					t.Errorf("@%s: %+v, want the bundle of %s", ref, res, want)
				}
			}
		})
	}
}

// TestBundleListNotApplied: the list omits bundles GitLab reads for a project
// addressed by an old path or not public, so it is not even read there, nor
// for a resource that is not GitLab-maintained or for an exact version.
func TestBundleListNotApplied(t *testing.T) {
	versions := []string{"1.0.0", "1.1.0"}
	f, s := newMaintained(t, versions, versions)
	f.routes["GET /api/v4/projects/group%2Fold"] = "301 /api/v4/projects/7"
	f.routes["GET /api/v4/projects/7"] = publicLib
	refused(t, s, "group/old", "~latest", "only under the project's current path, Group/Lib")
	for _, visibility := range []string{"private", "internal"} {
		f.routes["GET /api/v4/projects/group%2Flib"] = strings.Replace(publicLib, "public", visibility, 1)
		refused(t, s, "group/lib", "~latest", "not public")
	}
	f.routes["GET /api/v4/projects/group%2Flib"] = publicLib
	if res := resolve(t, s, lock.Component(fqdn+"/group/lib/build@1.0.0")); res.Resolved["step"] != "bundle" {
		t.Errorf("@1.0.0: %+v", res)
	}
	f.maintained = "" // unverified: the catalog's answer, the accepted limit
	f.routes["GET /api/v4/projects/7/repository/files/templates%2Fbuild.yml/raw?ref="+fmt.Sprintf("%040d", 2)] = "build: {script: x}\n"
	if res := resolve(t, s, lock.Component(fqdn+"/group/lib/build@~latest")); res.Resolved["step"] != "catalog" || res.Resolved["version"] != "1.1.0" {
		t.Errorf("unverified @~latest: %+v", res)
	}
	if f.listReads != 0 {
		t.Errorf("the list was read %d times", f.listReads)
	}
}

// TestBundleListRead: the list is read once, to its end, and only this
// server's rows of this project count; a list that cannot be read, or a
// version without the component, resolves nothing.
func TestBundleListRead(t *testing.T) {
	versions := []string{"1.0.0", "1.1.0"}
	f, s := newMaintained(t, versions, versions)
	f.bundleList = slices.Concat(bundleRows(fqdn, "group/other", "9.0.0"), bundleRows("other.example", "group/lib", "8.0.0"),
		f.bundleList, bundleRows(fqdn, "group/library", "7.0.0"))
	for _, address := range []string{"group/lib/build@~latest", "group/lib/build@1", "Group/Lib/build@1"} {
		if address[0] == 'G' { // GitLab ignores the case of the path
			f.routes["GET /api/v4/projects/Group%2FLib"] = publicLib
			q := url.Values{"server_fqdn": {fqdn}, "full_path": {"Group/Lib"}, "semver": {"1.1.0"}, "name": {"build"}}
			_, f.routes["GET "+bundleListPath+"/component?"+q.Encode()] = bundleRoute("1.1.0", 1, map[string]string{"templates/build.yml": bundledBuild})
		}
		if res := resolve(t, s, lock.Component(fqdn+"/"+address)); res.Resolved["version"] != "1.1.0" || res.Resolved["step"] != "bundle" {
			t.Errorf("%s: %+v", address, res)
		}
	}
	if f.listReads != 3 { // five rows, two a page
		t.Errorf("%d pages were read, want 3", f.listReads)
	}
	if _, err := s.Resolve(context.Background(), lock.Component(fqdn+"/group/lib/absent@1")); err == nil || !strings.Contains(err.Error(), "does not serve a component absent") {
		t.Errorf("a component the version does not have: %v", err)
	}

	for answer, why := range map[string]string{
		"":        "does not serve the list", // an instance before the endpoint: 404
		"500 x":   "HTTP 500",
		rest403:   "refused to list",
		"[broken": "bundled components: GET",
	} {
		f, s := newMaintained(t, versions, versions)
		f.bundleList = nil
		if answer != "" {
			f.routes["GET "+bundleListPath+"?per_page=100"] = answer
		}
		refused(t, s, "group/lib", "~latest", why)
	}
}

// endlessList answers every page of the bundle list with a next one, up to
// stop pages.
type endlessList struct {
	next        http.RoundTripper
	pages, stop int
}

func (e *endlessList) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := e.next.RoundTrip(req)
	if err == nil && req.URL.Path == bundleListPath {
		e.pages++
		resp.Header.Del("X-Next-Cursor")
		if e.pages < e.stop {
			resp.Header.Set("X-Next-Cursor", base64.StdEncoding.EncodeToString([]byte(`{"id":"0","_kd":"n"}`)))
		}
	}
	return resp, err
}

// TestBundleListBound: past maxBundleListPages nothing is resolved, and the
// list is not read again; maxBundleListPages pages are still read.
func TestBundleListBound(t *testing.T) {
	for _, tc := range []struct {
		stop int
		ok   bool
	}{{maxBundleListPages, true}, {maxBundleListPages + 1, false}} {
		_, s := newMaintained(t, []string{"1.0.0"}, []string{"1.0.0"})
		e := &endlessList{next: s.gitlab.client.Transport, stop: tc.stop}
		s.gitlab.client.Transport = e
		for range 2 {
			if tc.ok {
				resolve(t, s, lock.Component(fqdn+"/group/lib/build@~latest"))
			} else {
				refused(t, s, "group/lib", "~latest", "within 300 pages")
			}
		}
		if e.pages != maxBundleListPages {
			t.Errorf("stop %d: %d pages were read, want %d", tc.stop, e.pages, maxBundleListPages)
		}
	}
}
