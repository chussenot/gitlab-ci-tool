package online

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// Every test talks to an httptest server on the loopback interface: no
// real server is contacted.

const (
	sha1    = "1111111111111111111111111111111111111111"
	sha2    = "2222222222222222222222222222222222222222"
	token   = "glpat-SENTINEL-do-not-leak"
	fqdn    = "gitlab.example"
	maxBody = 1 << 20
)

// direct is a transport with no proxy, for the tests that hand Options a
// Transport (the address rule then does not apply).
func direct() http.RoundTripper { return &http.Transport{} }

// rewrite sends every request to srv, whatever its host: the gitlab source
// always talks to https://<fqdn>.
type rewrite struct{ srv *httptest.Server }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := url.Parse(r.srv.URL)
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = u.Scheme, u.Host
	return direct().RoundTrip(req)
}

func resolve(t *testing.T, s *Sources, req lock.Request) *lock.Resolution {
	t.Helper()
	res, err := s.Resolve(context.Background(), req)
	if err != nil {
		t.Fatalf("Resolve(%s): %v", req, err)
	}
	return res
}

func TestRemote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Private-Token") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("credentials sent to a remote URL: %v", r.Header)
		}
		switch r.URL.Path {
		case "/ok.yml":
			w.Header().Set("Content-Type", "text/plain; charset=ISO-8859-1")
			fmt.Fprint(w, "a:\n  script: x\n")
		case "/empty.yml":
		case "/big.yml":
			fmt.Fprint(w, strings.Repeat("x", 11))
		case "/down.yml":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			if code, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/status/")); err == nil {
				w.WriteHeader(code)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := New(Options{ServerFQDN: fqdn, Token: token, MaxBytes: maxBody, Transport: direct()})

	res := resolve(t, s, lock.Remote(srv.URL+"/ok.yml"))
	if res.Outcome != lock.Found || string(res.Content) != "a:\n  script: x\n" || res.Resolved["url"] != srv.URL+"/ok.yml" ||
		res.Charset == nil || *res.Charset != "ISO-8859-1" {
		t.Errorf("found: %+v", res)
	}
	if res := resolve(t, s, lock.Remote(srv.URL+"/missing.yml")); res.Outcome != lock.HTTPStatus || res.Failure.Status != 404 {
		t.Errorf("404: %+v", res)
	}
	// An empty 2xx body is no response to HTTParty: GitLab's "the response
	// was empty" (testdata/compat/include-forms/remote-empty-body.txtar).
	if res := resolve(t, s, lock.Remote(srv.URL+"/empty.yml")); res.Outcome != lock.EmptyResponse || res.Failure == nil {
		t.Errorf("empty: %+v", res)
	}
	// A 4xx GitLab retries or a client may see once (408, 425, 429) is not
	// GitLab's answer for the include, as a 5xx is not: nothing is locked.
	for _, code := range []int{408, 425, 429, 500, 502, 504} {
		if res, err := s.Resolve(context.Background(), lock.Remote(fmt.Sprintf("%s/status/%d", srv.URL, code))); err == nil {
			t.Errorf("HTTP %d: want an error, got %+v", code, res)
		}
	}
	if res := resolve(t, s, lock.Remote(srv.URL+"/status/410")); res.Outcome != lock.HTTPStatus || res.Failure.Status != 410 {
		t.Errorf("410: %+v", res)
	}
	for _, u := range []string{srv.URL + "/down.yml", "ftp://example.com/x.yml", "http://user:pw@127.0.0.1/x.yml"} {
		if _, err := s.Resolve(context.Background(), lock.Remote(u)); err == nil {
			t.Errorf("%s: want an error", u)
		}
	}
	small := New(Options{MaxBytes: 10, Transport: direct()})
	if _, err := small.Resolve(context.Background(), lock.Remote(srv.URL+"/big.yml")); err == nil {
		t.Error("a body over MaxBytes: want an error")
	}
}

func TestRemoteRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "a: 1\n") }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/same" {
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		if r.URL.Path == "/target" {
			fmt.Fprint(w, "b: 1\n")
			return
		}
		http.Redirect(w, r, other.URL+"/ci.yml", http.StatusFound)
	}))
	defer srv.Close()
	s := New(Options{MaxBytes: maxBody, Transport: direct()})
	if _, err := s.Resolve(context.Background(), lock.Remote(srv.URL+"/away")); err == nil || !strings.Contains(err.Error(), "another host") {
		t.Errorf("redirect to another host: %v", err)
	}
	if res := resolve(t, s, lock.Remote(srv.URL+"/same")); string(res.Content) != "b: 1\n" {
		t.Errorf("redirect on the same host: %+v", res)
	}
}

// TestPrivateAddress uses the guarded transport itself: the httptest server
// listens on loopback, which it refuses unless AllowPrivate.
func TestPrivateAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "a: 1\n") }))
	defer srv.Close()
	_, err := New(Options{MaxBytes: maxBody}).Resolve(context.Background(), lock.Remote(srv.URL+"/ci.yml"))
	if !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("loopback without AllowPrivate: %v, want ErrPrivateAddress", err)
	}
	if res := resolve(t, New(Options{MaxBytes: maxBody, AllowPrivate: true}), lock.Remote(srv.URL+"/ci.yml")); res.Outcome != lock.Found {
		t.Errorf("loopback with AllowPrivate: %+v", res)
	}
}

// TestInsecureHTTP: the gitlab source talks http:// to a local address, with
// the token, through the guarded transport.
func TestInsecureHTTP(t *testing.T) {
	f := &fakeGitLab{t: t, routes: map[string]string{
		"GET /api/v4/projects/group%2Flib":                                 project7,
		"GET /api/v4/projects/7/repository/commits/v1":                     `{"id":"` + sha1 + `"}`,
		"GET /api/v4/projects/7/repository/files/a.yml/raw?ref=" + sha1:    "a: 1\n",
		"GET /api/v4/projects/7/repository/files/away.yml/raw?ref=" + sha1: "301 /elsewhere", // to https://
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	o := Options{ServerFQDN: host, Token: token, MaxBytes: maxBody, AllowPrivate: true, InsecureHTTP: true}
	if res := resolve(t, New(o), lock.ProjectFile("group/lib", "v1", "a.yml")); res.Outcome != lock.Found || string(res.Content) != "a: 1\n" {
		t.Errorf("over http: %+v", res)
	}
	for _, got := range f.tokens {
		if got != token {
			t.Errorf("a request carried Private-Token %q", got)
		}
	}
	if _, err := New(o).Resolve(context.Background(), lock.ProjectFile("group/lib", "v1", "away.yml")); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("a redirect to another scheme: %v, want it refused", err)
	}
	// Without InsecureHTTP the same server is asked over TLS, which it lacks.
	n := len(f.tokens)
	o.InsecureHTTP = false
	if _, err := New(o).Resolve(context.Background(), lock.ProjectFile("group/lib", "v1", "a.yml")); err == nil || len(f.tokens) != n {
		t.Errorf("without InsecureHTTP: %v, want a TLS error and no request", err)
	}
	// AllowPrivate is still what allows a local address.
	o.InsecureHTTP, o.AllowPrivate = true, false
	if _, err := New(o).Resolve(context.Background(), lock.ProjectFile("group/lib", "v1", "a.yml")); !errors.Is(err, ErrPrivateAddress) || len(f.tokens) != n {
		t.Errorf("InsecureHTTP without AllowPrivate: %v, want ErrPrivateAddress", err)
	}
	// 192.0.2.1 is a documentation address: not local, so refused before
	// any packet leaves.
	o.ServerFQDN, o.AllowPrivate = "192.0.2.1", true
	if _, err := New(o).Resolve(context.Background(), lock.ProjectFile("group/lib", "v1", "a.yml")); !errors.Is(err, ErrInsecurePublic) {
		t.Errorf("an address that is not local: %v, want ErrInsecurePublic", err)
	}
}

// TestDialGuard runs the address rule alone: nothing is dialled.
func TestDialGuard(t *testing.T) {
	for _, tc := range []struct {
		address           string
		private, insecure bool
		want              error
	}{
		{"8.8.8.8:443", false, false, nil},
		{"8.8.8.8:443", true, false, nil},
		{"127.0.0.1:80", false, false, ErrPrivateAddress},
		{"127.0.0.1:80", true, false, nil},
		{"127.0.0.1:80", false, true, ErrPrivateAddress},
		{"127.0.0.1:80", true, true, nil},
		{"[::1]:80", true, true, nil},
		{"10.1.2.3:80", true, true, nil},
		{"192.168.1.1:80", true, true, nil},
		{"[fd00::1]:80", true, true, nil},
		{"[fe80::1%eth0]:80", true, true, nil},
		{"8.8.8.8:80", true, true, ErrInsecurePublic},
		{"8.8.8.8:80", false, true, ErrInsecurePublic},
		{"[::ffff:8.8.8.8]:80", true, true, ErrInsecurePublic},
		{"[2001:4860:4860::8888]:80", true, true, ErrInsecurePublic},
		{"[64:ff9b::808:808]:80", true, true, ErrInsecurePublic}, // 8.8.8.8 through NAT64
		{"[2002:808:808::1]:80", true, true, ErrInsecurePublic},  // 8.8.8.8 through 6to4
		{"100.64.0.1:80", true, true, ErrInsecurePublic},         // the carrier's network
	} {
		if err := guard(tc.private, tc.insecure)("tcp", tc.address, nil); !errors.Is(err, tc.want) {
			t.Errorf("guard(private=%v, insecure=%v)(%s) = %v, want %v", tc.private, tc.insecure, tc.address, err, tc.want)
		}
	}
}

func TestPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2001:4860:4860::8888": true,
		"127.0.0.1": false, "::1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "fe80::1": false, "fc00::1": false, "224.0.0.1": false, "ff02::1": false,
		"0.0.0.0": false, "0.1.2.3": false, "::": false,
		"100.64.0.1": false, "100.127.255.254": false, "::ffff:100.100.1.1": false, "100.63.255.255": true, "100.128.0.1": true,
		// The rest of the IANA special-purpose registries, with their edges.
		"192.0.0.1": false, "192.0.0.255": false, "192.0.1.0": true,
		"192.0.2.1": false, "192.0.3.0": true, "198.51.100.7": false, "198.51.101.0": true, "203.0.113.9": false, "203.0.114.0": true,
		"198.17.255.255": true, "198.18.0.0": false, "198.19.255.255": false, "198.20.0.0": true,
		"192.88.99.1": false, "223.255.255.255": true, "240.0.0.1": false, "255.255.255.255": false,
		"::ffff:8.8.8.8": true, "::ffff:127.0.0.1": false, "::ffff:198.18.0.1": false, "::ffff:240.0.0.1": false,
		"64:ff9b::7f00:1": false, "64:ff9b::808:808": false, "64:ff9b:1::1": false, "::7f00:1": false,
		"100::1": false, "2001::1": false, "2001:2::1": false, "2001:20::1": false, "2001:1ff:ffff::1": false, "2001:200::1": true,
		"2001:db8::1": false, "2001:db7:ffff::1": true, "2001:db9::1": true, "2002:7f00:1::1": false, "2003::1": true,
		"3fff::1": false, "3fff:fff:ffff::1": false, "3fff:1000::1": true, "2620:4f:8000::1": true,
		"5f00::1": false, "fdff::1": false, "febf::1": false, "fec0::1": false, "1fff::1": false, "4000::1": false,
	} {
		if got := public(netip.MustParseAddr(addr).Unmap()); got != want {
			t.Errorf("public(%s) = %v, want %v", addr, got, want)
		}
	}
}

// Answers recorded from GitLab 19.7.0-ee (tier 2, 2026-12-18), the shapes
// the fakes below serve.
const (
	// ciCatalogResource of a project that is not a catalog resource (or
	// does not exist, or is not visible).
	gqlNotCatalog = `{"errors":[{"message":"The resource that you are attempting to access does not exist or you don't have permission to perform this action","locations":[{"line":2,"column":3}],"path":["ciCatalogResource"]}],"data":{"ciCatalogResource":null}}`
	// ciCatalogBundledResource on an instance without bundles, or with the
	// ci_catalog_bundled_components flag off.
	gqlNoBundle = `{"data":{"ciCatalogBundledResource":null}}`
	// A repository read by a guest of a private project.
	rest403 = `403 {"message":"403 Forbidden"}`
)

// fakeGitLab answers the API calls of the gitlab source from routes keyed by
// "METHOD escaped-path?query"; GraphQL goes to graphql, or to bundle for the
// bundled-resource query.
type fakeGitLab struct {
	t       *testing.T
	routes  map[string]string
	graphql func(vars map[string]any) string
	bundle  string
	// bundleVersions are the versions of bundle, one page each, highest
	// first; maintained answers hiddenBundle's query.
	bundleVersions []string
	maintained     string
	// bundleList are the rows of the REST bundle list, two a page; without
	// it the instance does not serve the list.
	bundleList []string
	listReads  int
	tokens     []string
}

func (f *fakeGitLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.tokens = append(f.tokens, r.Header.Get("Private-Token"))
	if r.Method == http.MethodPost && r.URL.Path == "/api/graphql" {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Errorf("graphql body: %v", err)
		}
		if strings.Contains(body.Query, "ciCatalogBundledResource") {
			if body.Variables["serverFqdn"] != fqdn {
				f.t.Errorf("bundle query for server %v", body.Variables["serverFqdn"])
			}
			if strings.Contains(body.Query, "versions(") {
				fmt.Fprint(w, f.bundlePage(body.Variables))
				return
			}
			fmt.Fprint(w, cmp.Or(f.bundle, gqlNoBundle))
			return
		}
		if strings.Contains(body.Query, "verificationLevel") {
			fmt.Fprint(w, cmp.Or(f.maintained, `{"data":{"ciCatalogResource":{"verificationLevel":"UNVERIFIED"},"metadata":{"featureFlags":[]}}}`))
			return
		}
		if f.graphql == nil {
			fmt.Fprint(w, gqlNotCatalog)
			return
		}
		fmt.Fprint(w, f.graphql(body.Variables))
		return
	}
	if r.URL.Path == bundleListPath && f.bundleList != nil {
		f.bundleListPage(w, r)
		return
	}
	key := r.Method + " " + r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		key += "?" + r.URL.RawQuery
	}
	body, ok := f.routes[key]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if code, rest, isStatus := strings.Cut(body, " "); isStatus && (code == "500" || code == "403" || code == "301") {
		if code == "301" {
			w.Header().Set("Location", "https://"+r.Host+rest)
		}
		w.WriteHeader(map[string]int{"500": 500, "403": 403, "301": 301}[code])
		fmt.Fprint(w, rest)
		return
	}
	fmt.Fprint(w, body)
}

func newFake(t *testing.T, routes map[string]string) (*fakeGitLab, *Sources) {
	f := &fakeGitLab{t: t, routes: routes}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, New(Options{ServerFQDN: fqdn, Token: token, MaxBytes: maxBody, Transport: rewrite{srv}})
}

const project7 = `{"id":7,"path_with_namespace":"Group/Lib"}`

func TestProjectFile(t *testing.T) {
	f, s := newFake(t, map[string]string{
		"GET /api/v4/projects/group%2Flib":                                   project7,
		"GET /api/v4/projects/group%2Fmoved":                                 "301 /api/v4/projects/7", // recorded: 301 to the id
		"GET /api/v4/projects/7":                                             project7,
		"GET /api/v4/projects/group%2Fguest":                                 `{"id":4,"path_with_namespace":"group/guest"}`,
		"GET /api/v4/projects/4/repository/commits/v1":                       rest403,
		"GET /api/v4/projects/7/repository/commits/v1":                       `{"id":"` + sha1 + `"}`,
		"GET /api/v4/projects/7/repository/files/ci%2Fa.yml/raw?ref=" + sha1: "a: 1\n",
		"GET /api/v4/projects/7/repository/files/blank.yml/raw?ref=" + sha1:  " \n",
		"GET /api/v4/projects/7/repository/files/server.yml/raw?ref=" + sha1: "500 boom",
		// A guest gets the project (200); a 403 on the project itself is the
		// token's scope (no read_api), not GitLab's answer for the include.
		"GET /api/v4/projects/group%2Fscoped": rest403,
	})
	res := resolve(t, s, lock.ProjectFile("Group/Lib", "v1", "/ci/a.yml"))
	want := map[string]string{"project": "Group/Lib", "sha": sha1, "file": "ci/a.yml"}
	if res.Outcome != lock.Found || string(res.Content) != "a: 1\n" || fmt.Sprint(res.Resolved) != fmt.Sprint(want) {
		t.Errorf("found: %+v", res)
	}
	for _, tc := range []struct {
		req  lock.Request
		want string
	}{
		{lock.ProjectFile("nobody/lib", "v1", "a.yml"), lock.ProjectNotFound},
		{lock.ProjectFile("group/moved", "v1", "ci/a.yml"), lock.ProjectNotFound},
		// download_code denied: "not found or access denied", not the ref.
		{lock.ProjectFile("group/guest", "v1", "ci/a.yml"), lock.ProjectNotFound},
		{lock.ProjectFile("group/lib", "v2", "a.yml"), lock.RefNotFound},
		{lock.ProjectFile("group/lib", "-v1", "a.yml"), lock.RefNotFound},
		{lock.ProjectFile("group/lib", "v1", "nope.yml"), lock.FileNotFound},
		{lock.ProjectFile("group/lib", "v1", "blank.yml"), lock.FileEmpty},
	} {
		if res := resolve(t, s, tc.req); res.Outcome != tc.want {
			t.Errorf("%s: outcome %s, want %s", tc.req, res.Outcome, tc.want)
		}
	}
	if res, err := s.Resolve(context.Background(), lock.ProjectFile("group/scoped", "v1", "a.yml")); err == nil {
		t.Errorf("403 on the project: want an error, got %+v", res)
	}
	_, err := s.Resolve(context.Background(), lock.ProjectFile("group/lib", "v1", "server.yml"))
	if err == nil {
		t.Error("HTTP 500: want an error, not an outcome")
	} else if strings.Contains(err.Error(), token) {
		t.Errorf("the error holds the token: %v", err)
	}
	for _, got := range f.tokens {
		if got != token {
			t.Errorf("a request carried Private-Token %q", got)
		}
	}
}

// TestProjectAnonymous checks that without a token a project the API does
// not show, or whose repository it does not let read, is not resolved: the
// pipeline's user may see it. What anonymous reads do show stays certain.
func TestProjectAnonymous(t *testing.T) {
	f := &fakeGitLab{t: t, routes: map[string]string{
		"GET /api/v4/projects/group%2Flib":             project7,
		"GET /api/v4/projects/group%2Fmoved":           "301 /api/v4/projects/7",
		"GET /api/v4/projects/7":                       project7,
		"GET /api/v4/projects/group%2Fguest":           `{"id":4,"path_with_namespace":"group/guest"}`,
		"GET /api/v4/projects/4/repository/commits/v1": rest403,
		"GET /api/v4/projects/7/repository/commits/v1": `{"id":"` + sha1 + `"}`,
	}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	s := New(Options{ServerFQDN: fqdn, MaxBytes: maxBody, Transport: rewrite{srv}})
	for _, req := range []lock.Request{
		lock.ProjectFile("nobody/lib", "v1", "a.yml"),
		lock.ProjectFile("group/guest", "v1", "a.yml"),
		lock.ProjectTree("nobody/lib", "v1"),
	} {
		if res, err := s.Resolve(context.Background(), req); err == nil {
			t.Errorf("%s: want an error, got %+v", req, res)
		}
	}
	for _, tc := range []struct {
		req  lock.Request
		want string
	}{
		{lock.ProjectFile("group/moved", "v1", "a.yml"), lock.ProjectNotFound}, // no redirect, for anyone
		{lock.ProjectFile("group/lib", "v2", "a.yml"), lock.RefNotFound},
		{lock.ProjectFile("group/lib", "v1", "nope.yml"), lock.FileNotFound},
	} {
		if res := resolve(t, s, tc.req); res.Outcome != tc.want {
			t.Errorf("%s: outcome %s, want %s", tc.req, res.Outcome, tc.want)
		}
	}
}

func TestProjectTree(t *testing.T) {
	var page1 []string
	for i := range 99 {
		page1 = append(page1, fmt.Sprintf(`{"path":"f%02d.yml","type":"blob"}`, i))
	}
	page1 = append(page1, `{"path":"dir","type":"tree"}`)
	_, s := newFake(t, map[string]string{
		"GET /api/v4/projects/group%2Flib":                                                           project7,
		"GET /api/v4/projects/7/repository/commits/v1":                                               `{"id":"` + sha1 + `"}`,
		"GET /api/v4/projects/7/repository/tree?ref=" + sha1 + "&recursive=true&per_page=100&page=1": "[" + strings.Join(page1, ",") + "]",
		"GET /api/v4/projects/7/repository/tree?ref=" + sha1 + "&recursive=true&per_page=100&page=2": `[{"path":"dir/b.yml","type":"blob"},{"path":"A.yml","type":"blob"}]`,
	})
	res := resolve(t, s, lock.ProjectTree("group/lib", "v1"))
	lines := strings.Split(strings.TrimSuffix(string(res.Content), "\n"), "\n")
	if res.Outcome != lock.Found || len(lines) != 101 || lines[0] != "A.yml" || lines[100] != "f98.yml" || lines[1] != "dir/b.yml" {
		t.Errorf("tree: %d lines, first %q, last %q", len(lines), lines[0], lines[len(lines)-1])
	}
	if res.Resolved["sha"] != sha1 || res.Resolved["project"] != "Group/Lib" {
		t.Errorf("resolved: %v", res.Resolved)
	}
	if res := resolve(t, s, lock.ProjectTree("group/lib", "v9")); res.Outcome != lock.RefNotFound {
		t.Errorf("unknown ref: %+v", res)
	}
}

// endless answers every tree page full and every catalog page with a next
// one, up to stop pages (a server bug, or a hostile server, must not keep lock
// asking), and counts them.
type endless struct{ pages, stop int }

func (e *endless) RoundTrip(req *http.Request) (*http.Response, error) {
	body := `{"id":"` + sha1 + `"}`
	switch path := req.URL.Path; {
	case path == "/api/graphql":
		q, _ := io.ReadAll(req.Body)
		if strings.Contains(string(q), "ciCatalogBundledResource") {
			body = gqlNoBundle
			break
		}
		e.pages++
		body = fmt.Sprintf(`{"data":{"ciCatalogResource":{"versions":{"nodes":[],"pageInfo":{"hasNextPage":%t,"endCursor":"x"}}}}}`, e.pages < e.stop)
	case strings.HasSuffix(path, "/repository/tree"):
		e.pages++
		body = "[]"
		if e.pages < e.stop {
			body = "[" + strings.Repeat(`{"path":"a","type":"blob"},`, 99) + `{"path":"a","type":"blob"}]`
		}
	case !strings.Contains(path, "/repository/"):
		body = project7
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}, nil
}

// TestPaginationBound: past maxPages the request is not resolved, never cut
// short; maxPages pages are still read.
func TestPaginationBound(t *testing.T) {
	for _, req := range []lock.Request{lock.ProjectTree("group/lib", "v1"), lock.Component(fqdn + "/group/lib/build@~latest")} {
		e := &endless{stop: maxPages + 10}
		s := New(Options{ServerFQDN: fqdn, Token: token, MaxBytes: maxBody, Transport: e})
		if _, err := s.Resolve(context.Background(), req); err == nil || !strings.Contains(err.Error(), "pages") {
			t.Errorf("%s: %v, want an error naming the page limit", req, err)
		}
		if e.pages != maxPages {
			t.Errorf("%s: %d pages were read, want %d", req, e.pages, maxPages)
		}
		s = New(Options{ServerFQDN: fqdn, Token: token, MaxBytes: maxBody, Transport: &endless{stop: maxPages}})
		if _, err := s.Resolve(context.Background(), req); err != nil {
			t.Errorf("%s with %d pages: %v", req, maxPages, err)
		}
	}
}

func catalog(versions ...string) func(map[string]any) string {
	return func(vars map[string]any) string {
		if vars["fullPath"] != "Group/Lib" {
			return gqlNotCatalog
		}
		var nodes []string
		for i, v := range versions {
			if name, ok := vars["name"].(string); ok && name != v {
				continue
			}
			nodes = append(nodes, fmt.Sprintf(`{"name":%q,"commit":{"sha":"%040d"}}`, v, i+1))
		}
		return `{"data":{"ciCatalogResource":{"versions":{"nodes":[` + strings.Join(nodes, ",") +
			`],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}}`
	}
}

func TestComponent(t *testing.T) {
	routes := map[string]string{
		"GET /api/v4/projects/group%2Flib":               project7,
		"GET /api/v4/projects/group%2Fold":               "301 /api/v4/projects/7",
		"GET /api/v4/projects/7":                         project7,
		"GET /api/v4/projects/group%2Fguest":             `{"id":4,"path_with_namespace":"group/guest"}`,
		"GET /api/v4/projects/4/releases/r1":             rest403,
		"GET /api/v4/projects/7/releases/r1":             `{"tag_name":"r1","commit":{"id":"` + sha1 + `"}}`,
		"GET /api/v4/projects/7/repository/commits/main": `{"id":"` + sha2 + `"}`,
	}
	for _, sha := range []string{sha1, sha2, fmt.Sprintf("%040d", 1), fmt.Sprintf("%040d", 2), fmt.Sprintf("%040d", 3), fmt.Sprintf("%040d", 4)} {
		routes["GET /api/v4/projects/7/repository/files/templates%2Fbuild.yml/raw?ref="+sha] = "spec:\n---\nbuild: {script: x}\n"
		routes["GET /api/v4/projects/7/repository/files/templates%2Fdeploy%2Ftemplate.yml/raw?ref="+sha] = "deploy: {script: x}\n"
	}
	f, s := newFake(t, routes)

	for _, tc := range []struct {
		address                  string
		step, version, sha, path string
	}{
		{"gitlab.example/group/lib/build@r1", "release", "", sha1, "templates/build.yml"},
		{"gitlab.example/group/lib/deploy@main", "ref", "", sha2, "templates/deploy/template.yml"},
		// A renamed project is found through its redirect.
		{"gitlab.example/group/old/build@r1", "release", "", sha1, "templates/build.yml"},
	} {
		res := resolve(t, s, lock.Component(tc.address))
		r := res.Resolved
		if res.Outcome != lock.Found || r["step"] != tc.step || r["sha"] != tc.sha || r["path"] != tc.path || r["version"] != tc.version || r["project"] != "Group/Lib" {
			t.Errorf("%s: %+v", tc.address, res)
		}
	}
	for _, tc := range []struct{ address, msg string }{
		{"other.example/group/lib/build@r1", msgNotSupported},
		{"gitlab.example/group/lib/build", msgNotSupported},
		{"gitlab.example/build@r1", msgNotFound}, // no project path
		{"gitlab.example/group/lib/build@~latest", msgLatest},
		{"gitlab.example/group/lib/build@1.2", msgPartial},
		{"gitlab.example/group/lib/build@nope", msgNotFound},
		{"gitlab.example/group/lib/absent@main", msgNotFound},
	} {
		res := resolve(t, s, lock.Component(tc.address))
		if res.Outcome != lock.ComponentError || res.Failure.Message != tc.msg {
			t.Errorf("%s: %+v, want %q", tc.address, res, tc.msg)
		}
	}

	// What GitLab answers depends on what the token's user cannot see: a
	// project it cannot see (or that does not exist), a repository it cannot
	// read.
	for _, address := range []string{"gitlab.example/nobody/lib/build@r1", "gitlab.example/group/guest/build@r1"} {
		if _, err := s.Resolve(context.Background(), lock.Component(address)); err == nil || !strings.Contains(err.Error(), msgDenied) {
			t.Errorf("%s: %v, want an error naming both answers", address, err)
		}
	}

	f.graphql = catalog("v1.0.0", "1.2.0", "1.10.0-rc.1", "2.0.0")
	for _, tc := range []struct{ ref, version, sha string }{
		{"~latest", "2.0.0", fmt.Sprintf("%040d", 4)},
		{"1", "1.2.0", fmt.Sprintf("%040d", 2)},
		{"1.0", "v1.0.0", fmt.Sprintf("%040d", 1)},
		{"v1.0.0", "v1.0.0", fmt.Sprintf("%040d", 1)},
	} {
		res := resolve(t, s, lock.Component("gitlab.example/group/lib/build@"+tc.ref))
		if r := res.Resolved; res.Outcome != lock.Found || r["step"] != "catalog" || r["version"] != tc.version || r["sha"] != tc.sha {
			t.Errorf("@%s: %+v", tc.ref, res)
		}
	}
	// A catalog resource without a matching version is not found, not the
	// non-catalog message.
	if res := resolve(t, s, lock.Component("gitlab.example/group/lib/build@3")); res.Failure == nil || res.Failure.Message != msgNotFound {
		t.Errorf("@3 of a catalog resource: %+v", res)
	}
}

// TestCatalogTie: X and vX, both published, are one semver, and GitLab's order
// between them is not defined, so ~latest and a partial version that reach
// the tie are not resolved. The versions are those of the 2026-12-22 run
// (gct84x-probe/c-clean), in the order GraphQL gave.
func TestCatalogTie(t *testing.T) {
	routes := map[string]string{"GET /api/v4/projects/group%2Flib": project7}
	for i := range 10 {
		routes[fmt.Sprintf("GET /api/v4/projects/7/repository/files/templates%%2Fbuild.yml/raw?ref=%040d", i)] = "build: {script: x}\n"
	}
	f, s := newFake(t, routes)
	observed := catalog("v5.0.0", "5.0.0", "4.0.0", "v4.0.0", "3.0.0", "2.0.0-rc.1", "1.2.1", "v1.1.0", "1.0.0")
	sameCommit := func(vars map[string]any) string {
		return strings.Replace(observed(vars), fmt.Sprintf("%040d", 2), fmt.Sprintf("%040d", 1), 1)
	}
	for _, tc := range []struct {
		name    string
		graphql func(map[string]any) string
		ref     string
		want    string // the version locked, or the two of the tie
	}{
		{"observed", observed, "~latest", "v5.0.0|5.0.0"},
		{"observed", observed, "4", "4.0.0|v4.0.0"},
		{"two tags on one commit", sameCommit, "~latest", "v5.0.0|5.0.0"},
		{"the tie is not the highest match", observed, "3", "3.0.0"},
		{"the tie is not the highest version", catalog("4.0.0", "v4.0.0", "4.0.1"), "~latest", "4.0.1"},
		{"a prerelease is no tie", catalog("1.0.0", "v1.0.0-rc.1"), "~latest", "1.0.0"},
		{"one version listed twice", func(vars map[string]any) string {
			return strings.Replace(catalog("1.0.0", "1.0.0")(vars), fmt.Sprintf("%040d", 2), fmt.Sprintf("%040d", 1), 1)
		}, "1", "1.0.0"},
		{"build metadata only", catalog("1.0.0", "1.0.0"), "1", "1.0.0|1.0.0"},
		{"exact", observed, "5.0.0", "5.0.0"},
		{"exact", observed, "v5.0.0", "v5.0.0"},
		{"exact", observed, "v4.0.0", "v4.0.0"},
	} {
		f.graphql = tc.graphql
		res, err := s.Resolve(context.Background(), lock.Component(fqdn+"/group/lib/build@"+tc.ref))
		if first, second, tie := strings.Cut(tc.want, "|"); tie {
			if err == nil || !strings.Contains(err.Error(), "has "+first+" (commit ") || !strings.Contains(err.Error(), " and "+second+" (commit ") ||
				!strings.Contains(err.Error(), "for "+tc.ref+" is not defined") {
				t.Errorf("%s @%s: %+v, %v; want an error naming %s and %s", tc.name, tc.ref, res, err, first, second)
			}
			continue
		}
		if err != nil || res.Resolved["version"] != tc.want || res.Resolved["step"] != "catalog" {
			t.Errorf("%s @%s: %+v, %v; want %s", tc.name, tc.ref, res, err, tc.want)
		}
	}
}

func TestParseSemver(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3": "[1 2 3] false true", "v1.2.3": "[1 2 3] false true", "1.2.3-rc.1": "[1 2 3] true true",
		"1.2.3+build": "[1 2 3] false true", "01.2.3": "[0 0 0] false false", "1.2": "[0 0 0] false false",
	} {
		v, pre, ok := parseSemver(in)
		if got := fmt.Sprint(v, " ", pre, " ", ok); got != want {
			t.Errorf("parseSemver(%q) = %s, want %s", in, got, want)
		}
	}
}

// TestTokenOnlyInHeader checks the token reaches the server as
// Private-Token, and nowhere in what a failed resolution says.
func TestTokenOnlyInHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.String()+string(b), token) {
			t.Errorf("the token is in the URL or body: %s", r.URL)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	s := New(Options{ServerFQDN: fqdn, Token: token, MaxBytes: maxBody, Transport: rewrite{srv}})
	for _, req := range []lock.Request{lock.ProjectFile("g/p", "", "a.yml"), lock.Component("gitlab.example/g/p/c@1.0")} {
		_, err := s.Resolve(context.Background(), req)
		if err == nil || strings.Contains(err.Error(), token) {
			t.Errorf("%s: %v", req, err)
		}
	}
}

func TestGitLabBase(t *testing.T) {
	for fqdn, want := range map[string]string{
		"gitlab.com": "https://gitlab.com", "example.com:8443/gitlab/": "https://example.com:8443/gitlab",
		"evil.example@gitlab.com": "", "gitlab.com?x=1": "", "gitlab.com#x": "", "": "", "a\\b": "",
	} {
		got, err := gitLabBase("https", fqdn)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("gitLabBase(%q) = %q, %v; want %q", fqdn, got, err, want)
		}
	}
	_, s := newFake(t, nil)
	s.gitlab.base, s.gitlab.baseErr = gitLabBase("https", "evil.example@gitlab.com")
	if _, err := s.Resolve(context.Background(), lock.ProjectFile("g/p", "", "a.yml")); err == nil {
		t.Error("a server_fqdn with credentials: want an error")
	}
}
