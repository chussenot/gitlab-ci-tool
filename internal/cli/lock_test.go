package cli

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// runEnv is runIn with env.
func runEnv(t *testing.T, dir string, env Env, args ...string) result {
	t.Helper()
	t.Chdir(dir)
	var out, errb bytes.Buffer
	code := Main(args, nil, &out, &errb, env)
	return result{code, out.String(), errb.String()}
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func storeObjects(t *testing.T, dir string) []string {
	t.Helper()
	names, err := os.ReadDir(filepath.Join(dir, lock.StoreDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range names {
		out = append(out, n.Name())
	}
	return out
}

const templateCI = "include:\n  - template: Jobs/SAST.gitlab-ci.yml\nbuild:\n  script: echo\n"

// TestLockTemplate is the lockfile spec's template scenario, then "lock
// prunes and writes only on change" and "Unused entries are reported".
func TestLockTemplate(t *testing.T) {
	dir := writeCI(t, templateCI)
	clock := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	env := Env{Version: "test", Now: func() time.Time { return clock }}

	got := runEnv(t, dir, env, "lock")
	if got.code != 0 || got.stdout != ".gitlab-ci-tool.lock: 1 entries, written\n" {
		t.Fatalf("lock:\n%s", transcript(got))
	}
	first := readFile(t, filepath.Join(dir, lock.FileName))
	f, err := lock.Read(dir)
	if err != nil || len(f.Entries) != 1 {
		t.Fatalf("lockfile: %v\n%s", err, first)
	}
	e := f.Entries[0]
	if e.Key != "template Jobs/SAST.gitlab-ci.yml" || e.Resolved["path"] != "templates/Jobs/SAST.gitlab-ci.yml" ||
		f.GeneratedAt != "2026-12-18T12:00:00Z" || f.ContextDigest != "" || f.Tool != "test" {
		t.Errorf("entry:\n%s", first)
	}
	if objs := storeObjects(t, dir); len(objs) != 1 || "sha256:"+objs[0] != e.Digest {
		t.Errorf("store: %v, want the object of %s", objs, e.Digest)
	}

	// A second run an hour later: same bytes, timestamps included.
	clock = clock.Add(time.Hour)
	if got := runEnv(t, dir, env, "lock"); got.code != 0 || !strings.HasSuffix(got.stdout, "unchanged\n") {
		t.Errorf("second lock:\n%s", transcript(got))
	}
	if again := readFile(t, filepath.Join(dir, lock.FileName)); again != first {
		t.Errorf("an unchanged lockfile was rewritten:\n%s", again)
	}
	if got := runEnv(t, dir, env, "check"); got.code != 0 || strings.Contains(got.stdout+got.stderr, "SRC") {
		t.Errorf("check with the lockfile:\n%s", transcript(got))
	}

	// The include removed: check reports the entry, lock --offline prunes it.
	if err := os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte("build:\n  script: echo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runEnv(t, dir, env, "check"); got.code != 0 || !strings.Contains(got.stdout+got.stderr, "info SRC011: template Jobs/SAST.gitlab-ci.yml") {
		t.Errorf("check, entry unused:\n%s", transcript(got))
	}
	if got := runEnv(t, dir, env, "check", "--locked"); got.code != 0 || !strings.Contains(got.stdout+got.stderr, "warning SRC011") {
		t.Errorf("check --locked, entry unused:\n%s", transcript(got))
	}
	if got := runEnv(t, dir, env, "lock", "--offline"); got.code != 0 || got.stdout != ".gitlab-ci-tool.lock: 0 entries, written\n" {
		t.Errorf("lock --offline:\n%s", transcript(got))
	}
	if objs := storeObjects(t, dir); len(objs) != 0 {
		t.Errorf("store not pruned: %v", objs)
	}
}

// TestLockTemplateDrift: a template entry whose digest is not the bundle's
// is stale: check warns and uses the bundle, check --locked fails, lock
// re-locks it from the bundle.
func TestLockTemplateDrift(t *testing.T) {
	dir := writeCI(t, templateCI)
	if got := runIn(t, dir, "lock"); got.code != 0 {
		t.Fatalf("lock:\n%s", transcript(got))
	}
	name := filepath.Join(dir, lock.FileName)
	good := readFile(t, name)
	f, _ := lock.Read(dir)
	other := lock.Digest([]byte("an older bundle"))
	if err := os.WriteFile(name, []byte(strings.Replace(good, f.Entries[0].Digest, other, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runIn(t, dir, "check"); got.code != 0 || !strings.Contains(got.stdout+got.stderr, "warning SRC009: template Jobs/SAST.gitlab-ci.yml: the bundled template differs") {
		t.Errorf("check:\n%s", transcript(got))
	}
	if got := runIn(t, dir, "check", "--locked"); got.code != 2 || !strings.Contains(got.stdout+got.stderr, "error SRC010") {
		t.Errorf("check --locked:\n%s", transcript(got))
	}
	if got := runIn(t, dir, "lock", "--locked"); got.code != 2 || !strings.Contains(got.stderr, "error SRC010") {
		t.Errorf("lock --locked on a stale template:\n%s", transcript(got))
	}
	if f, _ := lock.Read(dir); f.Entries[0].Digest != other {
		t.Error("lock --locked rewrote a stale lockfile")
	}
	if got := runIn(t, dir, "lock"); got.code != 0 || !strings.HasSuffix(got.stdout, "written\n") {
		t.Errorf("lock:\n%s", transcript(got))
	}
	if f, _ := lock.Read(dir); f.Entries[0].Digest == other {
		t.Error("lock kept the drifted template digest")
	}
}

func TestLockExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		ci   string
		args []string
		code int
		want string
	}{
		{"empty token-env", templateCI, []string{"lock", "--token-env", ""}, 3, "--token-env"},
		{"dot", templateCI, []string{"lock", "--format", "dot"}, 3, `--format "dot"`},
		{"syntax error, json", "build: [\n", []string{"lock", "--format", "json"}, 1, `"summary": "not written: the configuration has an error"`},
		{"syntax error", "build: [\n", []string{"lock"}, 1, "not written"},
		{"remote include", "include: https://example.com/ci.yml\nbuild:\n  script: echo\n", []string{"lock"}, 2, "0 entries"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeCI(t, tc.ci)
			got := runIn(t, dir, tc.args...)
			if got.code != tc.code || !strings.Contains(got.stdout+got.stderr, tc.want) {
				t.Errorf("exit %d, want %d and %q:\n%s", got.code, tc.code, tc.want, transcript(got))
			}
			if _, err := os.Stat(filepath.Join(dir, lock.FileName)); tc.code != 2 && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("a lockfile was written: %v", err)
			}
		})
	}
	// A malformed lockfile is a usage error for lock too.
	dir := writeCI(t, templateCI)
	if err := os.WriteFile(filepath.Join(dir, lock.FileName), []byte(`{"lockfile_version": 2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runIn(t, dir, "lock"); got.code != 3 || !strings.Contains(got.stdout+got.stderr, "lockfile version 2 is not supported") {
		t.Errorf("lock on version 2:\n%s", transcript(got))
	}
}

// TestLockContextDigest: the lockfile records the --context digest, and a
// check with another context is stale.
func TestLockContextDigest(t *testing.T) {
	dir := writeCI(t, templateCI)
	ctx := filepath.Join(dir, "ctx.json")
	if err := os.WriteFile(ctx, []byte(`{"schema": "gitlab-ci-tool/context/v1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runIn(t, dir, "lock", "--context", ctx); got.code != 0 {
		t.Fatalf("lock --context:\n%s", transcript(got))
	}
	if f, _ := lock.Read(dir); f == nil || !strings.HasPrefix(f.ContextDigest, "sha256:") {
		t.Fatalf("context_digest not recorded: %+v", f)
	}
	if got := runIn(t, dir, "check"); got.code != 0 || !strings.Contains(got.stdout+got.stderr, "warning SRC009") || !strings.Contains(got.stdout+got.stderr, "context digest") {
		t.Errorf("check without the context:\n%s", transcript(got))
	}
}

// TestLockResolvedEdited: a hand-edited resolved.reference that would hide a
// floating reference (LINT010) makes the lockfile unreadable (exit 3).
func TestLockResolvedEdited(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	dir := writeCI(t, "include:\n  - component: gitlab.com/group/plain/build@main\n")
	if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network"); got.code != 0 {
		t.Fatalf("lock:\n%s", transcript(got))
	}
	if got := runIn(t, dir, "check"); got.code != 0 || !strings.Contains(got.stdout, "LINT010") {
		t.Errorf("check before the edit:\n%s", transcript(got))
	}
	name := filepath.Join(dir, lock.FileName)
	edited := strings.Replace(readFile(t, name), `"reference": "main"`, `"reference": "`+shaV1+`"`, 1)
	if err := os.WriteFile(name, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"check", "lock"} {
		if got := runIn(t, dir, cmd); got.code != 3 || !strings.Contains(got.stderr, "resolved.reference") {
			t.Errorf("%s after the edit:\n%s", cmd, transcript(got))
		}
	}
}

// countingTransport fails every request and counts them.
type countingTransport struct{ n atomic.Int32 }

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.n.Add(1)
	return nil, errors.New("the network is not allowed in this test")
}

// TestNoNetwork: no command but lock --allow-network builds a network
// source, so none sends a request, on configurations whose includes would
// need one. Both the transport lock would use and http.DefaultTransport
// count requests.
func TestNoNetwork(t *testing.T) {
	ct := &countingTransport{}
	saved := http.DefaultTransport
	http.DefaultTransport = ct
	t.Cleanup(func() { http.DefaultTransport = saved })
	ci := "include:\n  - remote: https://example.com/ci.yml\n  - project: g/p\n    file: a.yml\n  - component: gitlab.com/g/p/c@1.0\n" +
		"  - template: Jobs/SAST.gitlab-ci.yml\nbuild:\n  script: echo\n"
	dir := writeCI(t, ci)
	env := Env{Version: "test", Transport: ct}
	for _, args := range [][]string{
		{"check"}, {"check", "--offline"}, {"dump"}, {"includes"}, {"explain", "build.script"},
		{"trace", "--job", "build"}, {"where-used", ".gitlab-ci.yml"}, {"lock"}, {"lock", "--offline"},
		{"diff", ".gitlab-ci.yml", ".gitlab-ci.yml"},
	} {
		runEnv(t, dir, env, args...)
	}
	if n := ct.n.Load(); n != 0 {
		t.Errorf("%d requests were sent", n)
	}
}

// TestOnlyLockImportsOnline is the static half of the no-network rule:
// internal/source/online, the only package that dials, is imported by
// lock.go alone.
func TestOnlyLockImportsOnline(t *testing.T) {
	root := filepath.Join(testdata, "..", "..", "..")
	const online = `"github.com/chussenot/gitlab-ci-tool/internal/source/online"`
	var importers []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == ".git" || d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".") && path != root) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if imp.Path.Value == online {
				rel, _ := filepath.Rel(root, path)
				importers = append(importers, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strconv.Quote(strings.Join(importers, ",")); got != `"internal/cli/lock.go"` {
		t.Errorf("importers of internal/source/online: %s, want internal/cli/lock.go only", got)
	}
}

// tokenNet answers as net does and records the requests that carried a
// Private-Token header, and those that did not.
type tokenNet struct {
	net       http.RoundTripper
	with, not []string
	bad       []string // requests holding the token outside that header
	token     string
}

func (n *tokenNet) RoundTrip(req *http.Request) (*http.Response, error) {
	what := req.Method + " " + req.URL.String()
	if req.Header.Get("Private-Token") == n.token {
		n.with = append(n.with, what)
	} else {
		n.not = append(n.not, what)
	}
	h := req.Header.Clone()
	h.Del("Private-Token")
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	if strings.Contains(fmt.Sprint(what, h, string(body)), n.token) {
		n.bad = append(n.bad, what)
	}
	return n.net.RoundTrip(req)
}

// TestLockTokenNotLeaked: lock sends the token to the GitLab server, in the
// Private-Token header only, and to no other host; whatever it prints or
// writes, for the requests that succeed and those that fail, holds no token.
func TestLockTokenNotLeaked(t *testing.T) {
	const sentinel = "glpat-SENTINEL-not-to-be-written"
	t.Setenv("CI_TOOL_TEST_TOKEN", sentinel)
	dir := writeCI(t, "include:\n  - remote: https://example.com/ci.yml\n  - project: group/lib\n    ref: v1\n    file: a.yml\n"+
		"  - component: gitlab.com/group/comp/build@1.2\n  - component: gitlab.com/group/hidden/build@1.0.0\n")
	rt := &tokenNet{net: lockNet(), token: sentinel}
	got := runEnv(t, dir, Env{Version: "test", Transport: rt}, "lock", "--allow-network", "--token-env", "CI_TOOL_TEST_TOKEN")
	if got.code != 2 || !strings.Contains(got.stderr, "SRC013") {
		t.Errorf("want exit 2 and SRC013 for the hidden project:\n%s", transcript(got))
	}
	if want := "GET " + api + "/projects/group%2Flib"; !slices.Contains(rt.with, want) || !slices.Contains(rt.with, "POST https://gitlab.com/api/graphql") {
		t.Errorf("the token was not sent with %s and the GraphQL queries: %q", want, rt.with)
	}
	if want := []string{"GET https://example.com/ci.yml"}; !slices.Equal(rt.not, want) {
		t.Errorf("requests without the token %q, want %q", rt.not, want)
	}
	if rt.bad != nil {
		t.Errorf("the token is in the URL, the body or another header of %q", rt.bad)
	}
	if f, err := lock.Read(dir); err != nil || f == nil || len(f.Entries) != 4 || len(storeObjects(t, dir)) != 4 {
		t.Errorf("want the remote, the project's two files and the component locked: %+v, %v", f, err)
	}
	if strings.Contains(got.stdout+got.stderr, sentinel) {
		t.Errorf("the token is in the output:\n%s", transcript(got))
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.Contains(readFile(t, path), sentinel) {
			t.Errorf("the token is in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestLockInsecureHTTP: --insecure-http reads a plain-HTTP GitLab on a local
// address, with the token, and writes the lockfile an https server would give;
// without both network flags it is a usage error and sends nothing.
func TestLockInsecureHTTP(t *testing.T) {
	const secret = "glpat-SENTINEL-plain-http"
	t.Setenv("GITLAB_TOKEN", secret)
	net := lockNet()
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Private-Token") != secret {
			t.Errorf("%s: Private-Token %q", r.URL, r.Header.Get("Private-Token"))
		}
		r.URL.Scheme, r.URL.Host = "https", "gitlab.com" // as the routes name it
		resp, err := net.RoundTrip(r)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer srv.Close()
	dir := writeCI(t, "include:\n  - project: group/lib\n    ref: v1\n    file: a.yml\n")
	ctx := filepath.Join(dir, "ctx.json")
	if err := os.WriteFile(ctx, []byte(`{"schema": "gitlab-ci-tool/context/v1", "server_fqdn": "`+strings.TrimPrefix(srv.URL, "http://")+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{nil, {"--allow-network"}, {"--allow-private-network"}, {"--offline", "--allow-private-network"}} {
		got := runIn(t, dir, append([]string{"lock", "--context", ctx, "--insecure-http"}, flags...)...)
		if got.code != 3 || !strings.Contains(got.stderr, "--insecure-http") || requests != 0 {
			t.Errorf("--insecure-http with %q: %d requests, want a usage error:\n%s", flags, requests, transcript(got))
		}
	}
	got := runIn(t, dir, "lock", "--context", ctx, "--allow-network", "--allow-private-network", "--insecure-http")
	if got.code != 0 || requests == 0 {
		t.Fatalf("lock --insecure-http, %d requests:\n%s", requests, transcript(got))
	}
	if data := readFile(t, filepath.Join(dir, lock.FileName)); strings.Contains(data, "http:") || strings.Contains(data, secret) || strings.Contains(got.stdout+got.stderr, secret) {
		t.Errorf("the scheme or the token is recorded:\n%s", data)
	}
	if got := runIn(t, dir, "check", "--context", ctx, "--locked"); got.code != 0 {
		t.Errorf("check --locked:\n%s", transcript(got))
	}
}

// TestLockUnresolvedKeepsPins: a lock run that cannot resolve a request
// again (no network, a transport error) keeps the lockfile and the store as
// they are, says so and exits 2.
func TestLockUnresolvedKeepsPins(t *testing.T) {
	dir := writeCI(t, "include: https://example.com/ci.yml\n")
	ctx := filepath.Join(dir, "ctx.json")
	if err := os.WriteFile(ctx, []byte(`{"schema": "gitlab-ci-tool/context/v1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network"); got.code != 0 {
		t.Fatalf("lock --allow-network:\n%s", transcript(got))
	}
	name := filepath.Join(dir, lock.FileName)
	pinned, objs := readFile(t, name), storeObjects(t, dir)
	if len(objs) != 1 {
		t.Fatalf("store: %v", objs)
	}
	kept := func(what string, got result) {
		t.Helper()
		if got.code != 2 || !strings.Contains(got.stdout, "not written") {
			t.Errorf("%s: want exit 2 and not written:\n%s", what, transcript(got))
		}
		if readFile(t, name) != pinned {
			t.Errorf("%s rewrote the lockfile:\n%s", what, readFile(t, name))
		}
		if now := storeObjects(t, dir); len(now) != 1 || now[0] != objs[0] {
			t.Errorf("%s changed the store: %v", what, now)
		}
	}
	// A context the lockfile was not made with: stale, and no network.
	kept("lock --context", runIn(t, dir, "lock", "--context", ctx))
	// Every request again, through a failing network.
	kept("lock --update", runEnv(t, dir, Env{Version: "test", Transport: &countingTransport{}}, "lock", "--allow-network", "--update"))
	// A corrupt store object, offline.
	obj := filepath.Join(dir, lock.StoreDir, objs[0])
	if err := os.WriteFile(obj, []byte("altered"), 0o644); err != nil {
		t.Fatal(err)
	}
	kept("lock --offline", runIn(t, dir, "lock", "--offline"))
	if readFile(t, obj) != "altered" {
		t.Error("lock --offline rewrote the store object")
	}
}

// TestLockCrashKeepsPins: lock on a remote URL GitLab crashes on requests
// nothing, exits 1 and keeps the lockfile and the store.
func TestLockCrashKeepsPins(t *testing.T) {
	dir := writeCI(t, "include: https://example.com/ci.yml\n")
	if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network"); got.code != 0 {
		t.Fatalf("lock --allow-network:\n%s", transcript(got))
	}
	name := filepath.Join(dir, lock.FileName)
	pinned, objs := readFile(t, name), storeObjects(t, dir)
	ci := "include: ['https://example.com/a b.yml', 'https://example.com/ci.yml']\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte(ci), 0o644); err != nil {
		t.Fatal(err)
	}
	net := &countingTransport{}
	for _, args := range [][]string{{"lock"}, {"lock", "--allow-network"}, {"lock", "--allow-network", "--update"}} {
		got := runEnv(t, dir, Env{Version: "test", Transport: net}, args...)
		if out := got.stdout + got.stderr; got.code != 1 || !strings.Contains(out, "INC027") || !strings.Contains(out, "GitLab itself crashes here (URI::InvalidURIError)") ||
			!strings.Contains(out, "not written: the configuration has an error; the existing entries and store objects are kept") {
			t.Errorf("%v: want exit 1, INC027 and not written:\n%s", args, transcript(got))
		}
	}
	if n := net.n.Load(); n != 0 {
		t.Errorf("%d requests", n)
	}
	if readFile(t, name) != pinned || !slices.Equal(storeObjects(t, dir), objs) {
		t.Errorf("the lockfile or the store changed:\n%s", readFile(t, name))
	}
}

// TestServerFQDNVariable: CI_SERVER_FQDN is the context's server_fqdn in a
// component address, unless the context sets the variable; without a
// server_fqdn it is an unset variable.
func TestServerFQDNVariable(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	const component = "/group/comp/build@1.2\n"
	dir := writeCI(t, "include:\n  - component: gitlab.com"+component)
	if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network"); got.code != 0 {
		t.Fatalf("lock:\n%s", transcript(got))
	}
	writeFiles(t, dir, map[string]string{".gitlab-ci.yml": "include:\n  - component: $CI_SERVER_FQDN" + component})
	const explicit = `, "variables": [{"key": "CI_SERVER_FQDN", "value": "gitlab.com"}]`
	for _, tc := range []struct {
		name, fields string
		code         int
		unset        bool
	}{
		{"derived", `, "server_fqdn": "gitlab.com"`, 0, false},
		{"other server", `, "server_fqdn": "gitlab.example.com:8443/git"`, 2, false},
		{"explicit value wins", `, "server_fqdn": "gitlab.example.com"` + explicit, 0, false},
		{"no server_fqdn", ``, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFiles(t, dir, map[string]string{"ctx.json": `{"schema": "gitlab-ci-tool/context/v1"` + tc.fields + `}`})
			got := runIn(t, dir, "check", "--context", "ctx.json")
			if unset := strings.Contains(got.stdout+got.stderr, "LINT008"); got.code != tc.code || unset != tc.unset {
				t.Errorf("want exit %d, LINT008 %v:\n%s", tc.code, tc.unset, transcript(got))
			}
		})
	}
}
