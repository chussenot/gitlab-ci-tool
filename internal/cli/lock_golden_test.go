package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// fakeNet answers lock --allow-network's requests in memory, with no server:
// remote URLs and GitLab's REST API by "GET <url>", GitLab's GraphQL catalog
// query by the project's full path.
type fakeNet struct {
	routes  map[string]string
	catalog map[string]string // full path → GraphQL answer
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
		if strings.Contains(q.Query, "ciCatalogBundledResource") {
			body = `{"data":{"ciCatalogBundledResource":null}}`
		} else if b, ok := f.catalog[fmt.Sprint(q.Variables["fullPath"])]; ok {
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

func lockNet() *fakeNet {
	return &fakeNet{
		routes: map[string]string{
			"GET https://example.com/ci.yml":                                                                  remoteBody,
			"GET https://example.com/missing.yml":                                                             "404 not found",
			"GET https://example.com/busy.yml":                                                                "429 slow down",
			"GET " + api + "/projects/group%2Flib":                                                            `{"id":7,"path_with_namespace":"Group/Lib"}`,
			"GET " + api + "/projects/7/repository/commits/v1":                                                `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/7/repository/commits/" + shaV1:                                          `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/7/repository/files/a.yml/raw?ref=" + shaV1:                              "include: common.yml\nlib-job:\n  extends: .common\n  script: echo lib\n",
			"GET " + api + "/projects/7/repository/files/common.yml/raw?ref=" + shaV1:                         ".common:\n  image: alpine\n",
			"GET " + api + "/projects/group%2Ftree":                                                           `{"id":9,"path_with_namespace":"group/tree"}`,
			"GET " + api + "/projects/9/repository/commits/HEAD":                                              `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/9/repository/commits/" + shaV1:                                          `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/9/repository/files/a.yml/raw?ref=" + shaV1:                              "include: 'ci/*.yml'\n",
			"GET " + api + "/projects/9/repository/files/ci%2Fb.yml/raw?ref=" + shaV1:                         "tree-b:\n  script: echo b\n",
			"GET " + api + "/projects/9/repository/tree?ref=" + shaV1 + "&recursive=true&per_page=100&page=1": `[{"path":"a.yml","type":"blob"},{"path":"ci","type":"tree"},{"path":"ci/b.yml","type":"blob"},{"path":"ci/c.txt","type":"blob"}]`,
			"GET " + api + "/projects/group%2Fcomp":                                                           `{"id":8,"path_with_namespace":"group/comp"}`,
			"GET " + api + "/projects/group%2Fplain":                                                          `{"id":10,"path_with_namespace":"group/plain"}`,
			"GET " + api + "/projects/10/repository/commits/main":                                             `{"id":"` + shaV1 + `"}`,
			"GET " + api + "/projects/10/repository/files/templates%2Fbuild.yml/raw?ref=" + shaV1:             "plain-build:\n  script: echo plain\n",
			"GET " + api + "/projects/8/repository/files/templates%2Fbuild.yml/raw?ref=" + shaComp: "spec:\n  component: [name, version, reference]\n---\n" +
				"comp-build:\n  script: echo $[[ component.name ]] $[[ component.version ]] $[[ component.reference ]]\n",
		},
		catalog: map[string]string{
			"group/comp": `{"data":{"ciCatalogResource":{"versions":{"nodes":[{"name":"1.2.3","commit":{"sha":"` + shaComp +
				`"}}],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}}`,
		},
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
// remote URL": a masked variable in remote locations, not locked, failing,
// locked as found and as a 404. No output of any command and no file lock
// writes holds its value; the lockfile holds GitLab's masked form, by which
// check finds the entries again (golden lock-variables-masked).
func TestLockMaskedVariables(t *testing.T) {
	const secret = "s3cr3t-T0KEN-value"
	dir := writeCI(t, "include:\n  - remote: https://example.com/$TOKEN/ci.yml\n  - remote: https://example.com/$TOKEN/missing.yml\n"+
		"  - project: Grp/$TOKEN\n    file: a.yml\njob:\n  script: echo\n")
	ctx := `{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "TOKEN", "value": "` + secret + `", "masked": true}]}`
	if err := os.WriteFile(filepath.Join(dir, "ctx.json"), []byte(ctx), 0o644); err != nil {
		t.Fatal(err)
	}
	net := lockNet()
	net.routes["GET https://example.com/"+secret+"/ci.yml"] = remoteBody
	net.routes["GET https://example.com/"+secret+"/missing.yml"] = "404 not found"
	// GitLab downcases the project before it masks it (gct-f1m.15).
	net.routes["GET "+api+"/projects/grp%2F"+strings.ToLower(secret)] = `{"id":7,"path_with_namespace":"Grp/` + secret + `"}`
	net.routes["GET "+api+"/projects/7/repository/commits/HEAD"] = `{"id":"` + shaV1 + `"}`
	net.routes["GET "+api+"/projects/7/repository/commits/"+shaV1] = `{"id":"` + shaV1 + `"}`
	net.routes["GET "+api+"/projects/7/repository/files/a.yml/raw?ref="+shaV1] = "lib-job:\n  script: echo lib\n"
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	var b strings.Builder
	step := func(rt http.RoundTripper, args ...string) {
		got := runEnv(t, dir, Env{Version: "test", Transport: rt, Now: now}, append(args, "--context", "ctx.json")...)
		fmt.Fprintf(&b, "$ gitlab-ci-tool %s --context ctx.json\n%s", strings.Join(args, " "), transcript(got))
	}
	step(nil, "check")
	step(nil, "lock")
	ct := &countingTransport{}
	step(ct, "lock", "--allow-network")
	if ct.n.Load() == 0 {
		t.Error("lock --allow-network sent no request")
	}
	step(net, "lock", "--allow-network")
	data, err := os.ReadFile(filepath.Join(dir, lock.FileName))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&b, "--- %s ---\n%s", lock.FileName, data)
	step(nil, "check")
	step(nil, "includes")
	step(nil, "includes", "--format", "json")
	step(nil, "dump", "--format", "json")
	if l := leaks(secret, b.String()); l != nil {
		t.Errorf("the masked value (%q) is in the output or the lockfile:\n%s", l, b.String())
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "ctx.json" {
			return err
		}
		if l := leaks(secret, readFile(t, path)); l != nil {
			t.Errorf("the masked value (%q) is in %s", l, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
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
