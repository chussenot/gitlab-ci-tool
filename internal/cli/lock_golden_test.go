package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// fakeNet answers lock --allow-network's requests in memory, with no server:
// remote URLs and GitLab's REST API by "GET <url>", GitLab's GraphQL catalog
// query by the project's full path.
type fakeNet struct {
	routes  map[string]string
	catalog map[string]string // full path → GraphQL answer
	bundles map[string]string // full path → the bundle's one version
	// maintained are the GitLab-maintained resources whose bundles GraphQL
	// does not list.
	maintained map[string]bool
}

func (f *fakeNet) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := http.StatusNotFound, `{"message":"404 Not found"}`
	if req.Method == http.MethodPost && req.URL.Path == "/api/graphql" {
		var q struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&q); err != nil {
			return nil, err
		}
		// The answers GitLab 19.7.0-ee gives without bundles, and for a
		// project that is not a catalog resource.
		status, body = http.StatusOK, `{"errors":[{"message":"The resource that you are attempting to access does not exist or you don't have permission to perform this action","locations":[{"line":2,"column":3}],"path":["ciCatalogResource"]}],"data":{"ciCatalogResource":null}}`
		path := fmt.Sprint(q.Variables["fullPath"])
		if strings.Contains(q.Query, "ciCatalogBundledResource") {
			body = `{"data":{"ciCatalogBundledResource":null}}`
			if v, ok := f.bundles[path]; ok {
				body = `{"data":{"ciCatalogBundledResource":{"fullPath":"` + path + `","versions":{"nodes":[{"name":"` + v +
					`"}],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}}`
			}
		} else if strings.Contains(q.Query, "verificationLevel") {
			level := "UNVERIFIED"
			if f.maintained[path] {
				level = "GITLAB_MAINTAINED"
			}
			body = `{"data":{"ciCatalogResource":{"verificationLevel":"` + level + `"},"metadata":{"featureFlags":[]}}}`
		} else if b, ok := f.catalog[path]; ok {
			body = b
		}
	} else if b, ok := f.routes[req.Method+" "+req.URL.String()]; ok {
		status, body = http.StatusOK, b
		if code, rest, ok := strings.Cut(b, " "); ok && len(code) == 3 && code[0] >= '1' && code[0] <= '5' {
			_, _ = fmt.Sscan(code, &status)
			body = rest
		}
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)),
		Header: http.Header{}, Request: req, ContentLength: int64(len(body))}, nil
}

const (
	shaV1   = "1111111111111111111111111111111111111111"
	shaComp = "2222222222222222222222222222222222222222"
	api     = "https://gitlab.com/api/v4"
)

// remoteBody is a 120-byte remote file (the lockfile spec's "Found remote").
var remoteBody = "remote-job:\n  stage: test\n  script:\n    - echo remote\n" + strings.Repeat("#", 120-55) + "\n"

// bundledScan is the bundled components API's answer for the component scan
// of components/scan, version 2.1.0, whose template includes a local file.
func bundledScan() string {
	doc, _ := json.Marshal(map[string]any{"format_version": 1, "name": "scan", "version": "2.1.0", "sha": shaComp,
		"entry_path": "templates/scan.yml", "files": map[string]string{
			"templates/scan.yml": "spec:\n  component: [name, version]\n---\ninclude: /shared.yml\nscan:\n  extends: .shared\n  script: echo $[[ component.name ]] $[[ component.version ]]\n",
			"shared.yml":         ".shared:\n  image: alpine\n",
		}})
	out, _ := json.Marshal(map[string]string{"content": string(doc), "file_sha256": strings.TrimPrefix(lock.Digest(doc), "sha256:")})
	return string(out)
}

// listedScan is version v1.1.0 of components/listed, one file.
func listedScan() string {
	doc, _ := json.Marshal(map[string]any{"format_version": 1, "name": "scan", "version": "v1.1.0", "sha": shaComp,
		"entry_path": "templates/scan.yml", "files": map[string]string{
			"templates/scan.yml": "spec:\n  component: [name, version]\n---\nscan:\n  script: echo $[[ component.name ]] $[[ component.version ]]\n",
		}})
	out, _ := json.Marshal(map[string]string{"content": string(doc), "file_sha256": strings.TrimPrefix(lock.Digest(doc), "sha256:")})
	return string(out)
}

func lockNet() *fakeNet {
	return &fakeNet{
		bundles:    map[string]string{"components/scan": "2.1.0"},
		maintained: map[string]bool{"components/hidden": true, "components/listed": true},
		routes: map[string]string{
			"GET https://example.com/ci.yml":                                                                                                    remoteBody,
			"GET https://example.com/missing.yml":                                                                                               "404 not found",
			"GET https://example.com/busy.yml":                                                                                                  "429 slow down",
			"GET " + api + "/projects/group%2Flib":                                                                                              `{"id":7,"path_with_namespace":"Group/Lib"}`,
			"GET " + api + "/projects/7/repository/commits/v1":                                                                                  `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/7/repository/commits/" + shaV1:                                                                            `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/7/repository/files/a.yml/raw?ref=" + shaV1:                                                                "include: common.yml\nlib-job:\n  extends: .common\n  script: echo lib\n",
			"GET " + api + "/projects/7/repository/files/common.yml/raw?ref=" + shaV1:                                                           ".common:\n  image: alpine\n",
			"GET " + api + "/projects/group%2Ftree":                                                                                             `{"id":9,"path_with_namespace":"group/tree"}`,
			"GET " + api + "/projects/9/repository/commits/HEAD":                                                                                `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/9/repository/commits/" + shaV1:                                                                            `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/9/repository/files/a.yml/raw?ref=" + shaV1:                                                                "include: 'ci/*.yml'\n",
			"GET " + api + "/projects/9/repository/files/ci%2Fb.yml/raw?ref=" + shaV1:                                                           "tree-b:\n  script: echo b\n",
			"GET " + api + "/projects/9/repository/tree?ref=" + shaV1 + "&recursive=true&per_page=100&page=1":                                   `[{"path":"a.yml","type":"blob"},{"path":"ci","type":"tree"},{"path":"ci/b.yml","type":"blob"},{"path":"ci/c.txt","type":"blob"}]`,
			"GET " + api + "/ci/catalog/bundled_components/component?full_path=components%2Fscan&name=scan&semver=2.1.0&server_fqdn=gitlab.com": bundledScan(),
			"GET " + api + "/projects/components%2Fscan":                                                                                        `{"id":11,"path_with_namespace":"components/scan"}`,
			"GET " + api + "/projects/11/repository/commits/" + shaComp:                                                                         `{"id":"` + shaComp + `"}`,
			"GET " + api + "/projects/11/repository/files/shared.yml/raw?ref=" + shaComp:                                                        ".shared:\n  image: alpine\n",
			"GET " + api + "/projects/components%2Fhidden":                                                                                      `{"id":12,"path_with_namespace":"components/hidden","visibility":"public"}`,
			"GET " + api + "/projects/components%2Flisted":                                                                                      `{"id":13,"path_with_namespace":"components/listed","visibility":"public"}`,
			"GET " + api + "/ci/catalog/bundled_components?per_page=100": `[{"server_fqdn":"gitlab.com","full_path":"components/listed","semver":"v1.1.0","name":"scan","file_sha256":"00"},` +
				`{"server_fqdn":"gitlab.com","full_path":"components/listed","semver":"2.0.0-rc.1","name":"scan","file_sha256":"00"}]`,
			"GET " + api + "/ci/catalog/bundled_components/component?full_path=components%2Flisted&name=scan&semver=v1.1.0&server_fqdn=gitlab.com": listedScan(),
			"GET " + api + "/projects/group%2Fcomp":                                               `{"id":8,"path_with_namespace":"group/comp"}`,
			"GET " + api + "/projects/group%2Fplain":                                              `{"id":10,"path_with_namespace":"group/plain"}`,
			"GET " + api + "/projects/10/repository/commits/main":                                 `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/10/repository/files/templates%2Fbuild.yml/raw?ref=" + shaV1: "plain-build:\n  script: echo plain\n",
			"GET " + api + "/projects/8/repository/files/templates%2Fbuild.yml/raw?ref=" + shaComp: "spec:\n  component: [name, version, reference]\n---\n" +
				"comp-build:\n  script: echo $[[ component.name ]] $[[ component.version ]] $[[ component.reference ]]\n",
		},
		catalog: map[string]string{
			"group/comp": `{"data":{"ciCatalogResource":{"versions":{"nodes":[{"name":"1.2.3","commit":{"sha":"` + shaComp +
				`"}}],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}}`,
			"components/listed": `{"data":{"ciCatalogResource":{"versions":{"nodes":[{"name":"v1.1.0","commit":{"sha":"` + shaV1 +
				`"}}],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}}`,
			"components/hidden": `{"data":{"ciCatalogResource":{"versions":{"nodes":[{"name":"1.0.0","commit":{"sha":"` + shaComp +
				`"}}],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}}`,
		},
	}
}

// roundTrip is a transport made of a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// TestLockRefusedURL: a remote URL GitLab refuses before it connects is not
// requested, even with --allow-network. In lint mode, check does not claim the
// error of a URL on which GitLab crashes.
func TestLockRefusedURL(t *testing.T) {
	for url, lintExit := range map[string]int{
		"ssh://example.com/x.yml": 1, "git://example.com/x.yml": 1, "ftp://example.com/x.yml": 1, "HTTPS://example.com/x.yml": 1,
		"https:///x.yml": 1, "https://example.com:65536/x.yml": 1, "https://169.254.169.254/x.yml": 1,
		"https:x.yml": 2, "ssh://example.com/a b.yml": 2,
	} {
		dir := writeCI(t, "include:\n  - remote: "+url+"\njob:\n  script: echo\n")
		env := Env{Version: "test", Now: time.Now, Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
			t.Errorf("%s: requested %s", url, req.URL)
			return nil, io.ErrUnexpectedEOF
		})}
		runEnv(t, dir, env, "lock", "--allow-network")
		if got := runEnv(t, dir, env, "check"); got.code != 1 {
			t.Errorf("%s: check exits %d, want 1\n%s", url, got.code, transcript(got))
		}
		if got := runEnv(t, dir, env, "check", "--format", "gitlab"); got.code != lintExit || strings.Contains(got.stdout, "Undefined error") {
			t.Errorf("%s: check --format gitlab exits %d, want %d\n%s", url, got.code, lintExit, transcript(got))
		}
	}
}

// TestLockGoldens are the lockfile spec's lock-* goldens: lock in a
// temporary directory, the lockfile it writes, then check and includes
// reading it, with every request answered in memory.
func TestLockGoldens(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "") // every request is anonymous
	for _, tc := range []struct {
		name, ci string
		args     []string
		explain  string
		extra    []string // a further command, run last
	}{
		{"lock-remote", "include: https://example.com/ci.yml\n", []string{"--allow-network"}, "", nil},
		{"lock-remote-404", "include: https://example.com/missing.yml\njob:\n  script: echo\n", []string{"--allow-network"}, "", nil},
		{"lock-project-file", "include:\n  - project: Group/Lib\n    ref: v1\n    file: a.yml\n", []string{"--allow-network"}, "lib-job.image", nil},
		{"lock-project-ref-not-found", "include:\n  - project: group/lib\n    ref: nope\n    file: a.yml\n", []string{"--allow-network"}, "", nil},
		{"lock-component", "include:\n  - component: gitlab.com/group/comp/build@1.2\n", []string{"--allow-network"}, "comp-build.script", nil},
		{"lock-project-tree", "include:\n  - project: group/tree\n    file: a.yml\n", []string{"--allow-network"}, "", nil},
		{"lock-includes-json", "include:\n  - project: Group/Lib\n    ref: v1\n    file: a.yml\n  - component: gitlab.com/group/comp/build@1.2\n",
			[]string{"--allow-network"}, "", []string{"includes", "--format", "json"}},
		// A branch floats (LINT010); a project the token's user cannot see is
		// not resolved, whatever GitLab would answer (ADR-0013).
		{"lock-component-branch", "include:\n  - component: gitlab.com/group/plain/build@main\n", []string{"--allow-network"}, "", nil},
		{"lock-component-not-visible", "include:\n  - component: gitlab.com/group/hidden/build@1.0.0\njob:\n  script: echo\n", []string{"--allow-network"}, "", nil},
		// A component bundled with the instance (ADR-0013, step 3), one found in
		// the REST bundle list, and one the instance may bundle but does not
		// say: not resolved.
		{"lock-component-bundled", "include:\n  - component: gitlab.com/components/scan/scan@2\n", []string{"--allow-network"}, "scan.script", nil},
		{"lock-component-bundle-list", "include:\n  - component: gitlab.com/components/listed/scan@~latest\n", []string{"--allow-network"}, "scan.script", nil},
		{"lock-component-bundle-unknown", "include:\n  - component: gitlab.com/components/hidden/scan@~latest\njob:\n  script: echo\n", []string{"--allow-network"}, "", nil},
		{"lock-json", "include:\n  - remote: https://example.com/ci.yml\n  - remote: https://example.com/busy.yml\n",
			[]string{"--allow-network", "--format", "json"}, "", []string{"lock", "--format", "json"}},
		// Access- and time-dependent answers are not resolved, not locked:
		// anonymous, a project GitLab may show the pipeline's user; a 429.
		{"lock-project-not-visible", "include:\n  - project: group/hidden\n    ref: v1\n    file: a.yml\njob:\n  script: echo\n", []string{"--allow-network"}, "", nil},
		{"lock-remote-429", "include: https://example.com/busy.yml\njob:\n  script: echo\n", []string{"--allow-network"}, "", nil},
		{"lock-network-disabled", "include: https://example.com/ci.yml\njob:\n  script: echo\n", nil, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeCI(t, tc.ci)
			env := Env{Version: "test", Transport: lockNet(), Now: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }}
			var b strings.Builder
			step := func(args ...string) {
				got := runEnv(t, dir, env, args...)
				fmt.Fprintf(&b, "$ gitlab-ci-tool %s\n%s", strings.Join(args, " "), transcript(got))
			}
			step(append([]string{"lock"}, tc.args...)...)
			if data, err := os.ReadFile(filepath.Join(dir, lock.FileName)); err == nil {
				fmt.Fprintf(&b, "--- %s ---\n%s", lock.FileName, data)
			}
			step("check")
			step("includes")
			if tc.explain != "" {
				step("explain", tc.explain)
			}
			if tc.extra != nil {
				step(tc.extra...)
			}
			golden := filepath.Join(testdata, "golden", tc.name+".golden")
			if *update {
				if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/cli -update)", err)
			}
			if string(want) != b.String() {
				t.Errorf("output differs from %s (run with -update to accept):\n--- want\n%s\n--- got\n%s", golden, want, b.String())
			}
		})
	}
}

// TestLockMaskedVariables is the include-rules spec's "Masked token in a
// remote URL": an external include built from a masked variable is never
// requested, never locked and never checked (TOOL001, exit 2), in check and
// in lock, with or without the network; the include beside it that uses no
// masked variable is locked as usual. No output, no request and no file
// holds the value, and a second lock leaves the lockfile byte-unchanged
// (golden lock-variables-masked).
func TestLockMaskedVariables(t *testing.T) {
	const secret = "s3cr3t-T0KEN-value"
	dir := writeCI(t, "include:\n  - remote: https://example.com/$TOKEN/ci.yml\n  - remote: https://example.com/ci.yml\n"+
		"  - project: Grp/$TOKEN\n    file: a.yml\n  - component: gitlab.com/grp/lib/$TOKEN@1.0.0\njob:\n  script: echo\n")
	writeMaskedContext(t, dir, "TOKEN", secret)
	rec := &recorder{net: lockNet()}
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	var b strings.Builder
	step := func(rt http.RoundTripper, args ...string) {
		got := runEnv(t, dir, Env{Version: "test", Transport: rt, Now: now}, append(args, "--context", "ctx.json")...)
		fmt.Fprintf(&b, "$ gitlab-ci-tool %s --context ctx.json\n%s", strings.Join(args, " "), transcript(got))
		if got.code != diag.ExitIncomplete {
			t.Errorf("%s: exit %d, want 2", strings.Join(args, " "), got.code)
		}
	}
	step(nil, "check")
	step(nil, "lock")
	step(rec, "lock", "--allow-network")
	if want := []string{"GET https://example.com/ci.yml"}; !slices.Equal(rec.urls, want) {
		t.Errorf("requests %q, want %q", rec.urls, want)
	}
	data, err := os.ReadFile(filepath.Join(dir, lock.FileName))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&b, "--- %s ---\n%s", lock.FileName, data)
	step(nil, "check")
	step(nil, "includes")
	step(nil, "includes", "--format", "json")
	step(nil, "dump", "--format", "json")
	step(rec, "lock", "--allow-network")
	if again, err := os.ReadFile(filepath.Join(dir, lock.FileName)); err != nil || string(again) != string(data) {
		t.Errorf("a second lock changed the lockfile (%v):\n%s", err, again)
	}
	if l := leaks(secret, b.String()); l != nil {
		t.Errorf("the masked value (%q) is in the output or the lockfile:\n%s", l, b.String())
	}
	noLeak(t, dir, nil, rec, secret)
	golden := filepath.Join(testdata, "golden", "lock-variables-masked.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/cli -update)", err)
	}
	if string(want) != b.String() {
		t.Errorf("output differs from %s (run with -update to accept):\n--- want\n%s\n--- got\n%s", golden, want, b.String())
	}
}

// TestLockData checks how lock --format json compares the lockfile found
// with the one left on disk.
func TestLockData(t *testing.T) {
	entry := func(url, digest, at string) *lock.Entry {
		r := lock.Remote(url)
		return &lock.Entry{Key: r.Key(), Type: r.Type, Request: r, Outcome: lock.Found, Resolved: map[string]string{"url": url}, Digest: digest, ResolvedAt: at}
	}
	old := &lock.File{Entries: []*lock.Entry{entry("[MASKED]", "a", "t1"), entry("gone", "a", "t1"), entry("moved", "a", "t1"), entry("same", "a", "t1")}}
	now := &lock.File{Entries: []*lock.Entry{entry("moved", "b", "t2"), entry("new", "a", "t2"), entry("same", "a", "t2")}}
	lists := func(d lockData) string {
		return fmt.Sprint("added ", d.Added, " updated ", d.Updated, " kept ", d.Kept, " pruned ", d.Pruned, " dropped ", d.Dropped)
	}
	got := lists(newLockData(old, now, []string{"remote [MASKED]"}, nil, 0, true, ""))
	if want := "added [remote new] updated [remote moved] kept [remote same] pruned [remote gone] dropped [remote [MASKED]]"; got != want {
		t.Errorf("rewritten:\n%s\nwant\n%s", got, want)
	}
	// Not written: everything is still there, whatever could be dropped.
	if d := newLockData(old, old, []string{"remote [MASKED]"}, nil, 2, false, ""); len(d.Kept) != 4 || len(d.Dropped)+len(d.Pruned) != 0 {
		t.Errorf("not written: %s", lists(d))
	}
	if d := newLockData(nil, nil, nil, nil, 1, false, ""); len(d.Added)+len(d.Kept) != 0 {
		t.Errorf("no lockfile: %s", lists(d))
	}
}
