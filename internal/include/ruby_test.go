package include

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

var meta = tree.Meta{Deriv: prov.Parse(prov.PointSpan(prov.Pos{Line: 1, Col: 1}), prov.ParseDetail{})}

func str(s string) *tree.Node { return tree.NewStr(s, meta) }
func sym(s string) *tree.Node { return tree.NewSym(s, meta) }

func mapOf(kv ...*tree.Node) *tree.Node {
	b := tree.NewMapBuilder(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		b.Set(kv[i], kv[i+1])
	}
	return b.Node(meta)
}

func TestRubyInspect(t *testing.T) {
	tests := []struct {
		n    *tree.Node
		want string
	}{
		{str("a\"b\n#{x}"), `"a\"b\n\#{x}"`},
		{sym("a"), ":a"},
		{sym("a b"), `:"a b"`},
		{tree.NewSeq([]*tree.Node{str("a.yml"), tree.NewNull(meta), tree.NewInt(1, meta)}, meta), `["a.yml", nil, 1]`},
		{mapOf(sym("a"), tree.NewInt(1, meta), sym("b c"), str("x"), str("k"), tree.NewNull(meta)), `{a: 1, "b c": "x", "k" => nil}`},
		{mapOf(), "{}"},
	}
	for _, tt := range tests {
		if got := rubyInspect(tt.n, true); got != tt.want {
			t.Errorf("inspect %v = %s, want %s", tt.n, got, tt.want)
		}
	}
	// Ruby 3.3, the default profile's.
	h := mapOf(sym("a"), tree.NewInt(1, meta), sym("b c"), str("x"), str("k"), tree.NewNull(meta))
	if got, want := rubyToS(h, false), `{:a=>1, :"b c"=>"x", "k"=>nil}`; got != want {
		t.Errorf("Ruby 3.3 to_s = %s, want %s", got, want)
	}
	if got := rubyToS(tree.NewNull(meta), false); got != "" {
		t.Errorf("nil.to_s = %q", got)
	}
	if got := rubyToS(tree.NewFloat(1, meta), false); got != "1.0" {
		t.Errorf("1.0.to_s = %q", got)
	}
}

func TestRubyToJSON(t *testing.T) {
	n := mapOf(sym("foo"), str("b\"a\\r\n\x01/é"), sym("n"), tree.NewNull(meta), sym("l"),
		tree.NewSeq([]*tree.Node{tree.NewBool(true, meta), tree.NewInt(2, meta)}, meta))
	want := `{"foo":"b\"a\\r\n\u0001/é","n":null,"l":[true,2]}`
	if got := rubyToJSON(n, false); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Recorded on both Rubies: ActiveSupport escapes for HTML, in keys too.
	n = mapOf(str("a<b"), str("c>d&e \u2028"), mapOf(str("x"), str("y")), tree.NewNull(meta))
	for ruby34, key := range map[bool]string{false: `{\"x\"=\u003e\"y\"}`, true: `{\"x\" =\u003e \"y\"}`} {
		want := `{"a\u003cb":"c\u003ed\u0026e \u2028","` + key + `":null}`
		if got := rubyToJSON(n, ruby34); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

func TestRemoveLeadingSlashes(t *testing.T) {
	for in, want := range map[string]string{
		"/a.yml": "a.yml", "///a.yml": "a.yml", "a.yml": "a.yml", "a/b": "a/b",
		"": "", "a\n/b": "a\nb", "./a": "./a",
	} {
		if got := removeLeadingSlashesString(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestValidURL(t *testing.T) {
	for in, want := range map[string]bool{
		"https://x/ci.yml": true, " http://x ": true, //nolint:gocritic // the padding is the point: validURL strips it "git://x": true, "ssh://x": true,
		"HTTPS://x": false, "ftp://x": false, "ci.yml": false, "c:/x.yml": false,
		"a/b:c": false, "": false, "https:x": true,
		// Addressable refuses the port, the host, or a URL with nothing after the scheme.
		"https://x:80a/c.yml": false, "https://x:%38/c.yml": true, "https://x:%ff/c.yml": false, "https://x:/c.yml": true,
		"https://a b/c.yml": false, "https://a<b/c.yml": false, "https://[a%b]/c.yml": false, "https://[a b": false,
		"https://?c.yml": false, "https:#c.yml": false, "git:?c.yml": true, "https:///c.yml": true,
		// The credentials are dropped first, a port on another line than theirs is not.
		"https://u:p@s?/#s@x/c.yml": true, "https://a:b\nc@/x.yml": false,
		"\u00a0https://x/c.yml": false, "https://x\u00a0/c.yml": false,
	} {
		if got := validURL(tree.Text(in)); got != want {
			t.Errorf("validURL(%q) = %v", in, got)
		}
	}
}

// TestURIParses holds answers of uri 1.1.2, the same on both Rubies.
func TestURIParses(t *testing.T) {
	for in, want := range map[string]bool{
		"https://x/c.yml": true, "ssh:c.yml": true, "https:/c.yml": true, "git:?c.yml": true, "https:///c.yml": true,
		"https://u:p@x:80/a%20b.yml?a b[]{}|é.yml": false, "https://u:p@x:80/a%20b.yml?a b[]{}|.yml": true,
		"https://x/a b.yml": false, " https://x/c.yml": false, "https://x/c.yml\n": false, "https://x/é.yml": false,
		"https://x/%zz.yml": false, "https://x/%4z.yml": false, "https://x/[a].yml": false, "https://x/a|b.yml": false,
		"https://u@v@x/c.yml": false, "https://x:%38/c.yml": false, "https://a:b:80/c.yml": false,
		"https://x/#a/b?c.yml": true, "https://x/#a#b.yml": false, "https://x/#a b.yml": false,
		// A bad escape in a query needs two characters that are no digit; an opaque URI has no query.
		"https://x/?%zz.yml": false, "https://x/?%4z.yml": true, "https://x/?a%": true, "https://x/?%\nz4": true, "ssh:a?%zz.yml": true,
		"https://[::1]/c.yml": true, "https://[1:2:3:4:5:6:1.2.3.4]/c.yml": true, "https://[v1.a:b]/c.yml": true,
		"https://[1::2::3]/c.yml": false, "https://[12345::]/c.yml": false, "https://[::1.2.3.256]/c.yml": false, "https://[zz]/c.yml": false,
	} {
		if got := readRemoteURL(in).raises == ""; got != want {
			t.Errorf("readRemoteURL(%q) parses: %v", in, got)
		}
	}
}

// TestReadRemoteURL holds the answers of HTTParty 0.24.3 and of GitLab's
// UrlBlocker up to the DNS lookup, the same on both Rubies.
func TestReadRemoteURL(t *testing.T) {
	const port, host, meta = "Port is invalid", "Hostname or IP address invalid", "Requests to cloud metadata endpoints are not allowed"
	raises, scheme := remoteURL{raises: invalidURI}, remoteURL{scheme: true}
	for in, want := range map[string]remoteURL{
		"ssh://x:99999/c.yml": scheme, "ssh:///c.yml": scheme, "git:?c.yml": scheme, "git:": scheme, "git://": scheme,
		"ssh:c.yml?%zz": scheme, "ssh://169.254.169.254/x.yml": scheme, "ssh://x/c.yml?%zz": raises, "git:?a%zz.yml": raises,
		"http:c.yml": {raises: noRequestPath}, "https:c.yml?a": {raises: noRequestPath},
		"https:/c.yml": {blocked: host}, "https:///c.yml": {blocked: host}, "https://:80/c.yml": {blocked: host}, "https://@/c.yml": {blocked: host},
		"https://%41x/c.yml": {blocked: host}, "https://-x/c.yml": {blocked: host}, "https://a%41/c.yml": {}, "https://x?c.yml": {},
		"https://:65536/c.yml": {blocked: port}, "https://x:065536/c.yml": {blocked: port}, "https://u:p@x:99999999999999999999999/c.yml": {blocked: port},
		"https://x:65535/c.yml": {}, "https://x:000065535/c.yml": {}, "https://x:/c.yml": {}, "https://x:0/c.yml": {},
		"https://[::1]/c.yml": {}, "https://[v1.a:b]/c.yml": {}, "https://localhost/c.yml": {},
		"https://Metadata.Google.Internal/c.yml": {blocked: meta}, "https://metadata.google.internal./c.yml": {}, "https://metadata%2Egoogle.internal/c.yml": {},
		"https://100.100.100.200/c.yml": {blocked: meta}, "https://192.0.0.192:80/c.yml": {blocked: meta}, "https://169.254.169.253/c.yml": {}, "https://0169.254.169.254/c.yml": {},
		"https://[FD00:0EC2:0::0254]/c.yml": {blocked: meta}, "https://[::ffff:169.254.169.254]/c.yml": {blocked: meta},
		"https://[::a9fe:a9fe]/c.yml": {blocked: meta}, "https://[64:ff9b::a9fe:a9fe]/c.yml": {},
	} {
		if got := readRemoteURL(in); got != want {
			t.Errorf("readRemoteURL(%q) = %+v, want %+v", in, got, want)
		}
	}
}

// TestRecordedURLs replays testdata/recorded.json, what GitLab's address check
// and its HTTP client, up to the DNS lookup, answered (testdata/probe.rb).
// Only a URL the address check accepts reaches the client.
func TestRecordedURLs(t *testing.T) {
	raw, err := os.ReadFile("testdata/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		URL    string
		Pad    int
		Binary bool
		Valid  bool
		Answer string
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 500 {
		t.Errorf("only %d recorded URLs", len(rows))
	}
	for _, r := range rows {
		url := r.URL + strings.Repeat("a", r.Pad)
		text := tree.Text(url)
		if r.Binary {
			text = tree.TextOf(tree.NewBytes([]byte(url), meta), false)
		}
		if got := validURL(text); got != r.Valid {
			t.Errorf("validURL(%q + %d, binary %v) = %v", r.URL, r.Pad, r.Binary, got)
		}
		if !r.Valid {
			continue
		}
		got := "request"
		switch u := readRemoteURL(url); {
		case u.raises != "":
			got = "raises: " + u.raises
		case u.scheme:
			got = "scheme"
		case u.blocked != "":
			got = "blocked: " + u.blocked
		}
		if got != r.Answer {
			t.Errorf("readRemoteURL(%q + %d): %s, GitLab: %s", r.URL, r.Pad, got, r.Answer)
		}
	}
}

func TestYAMLExtension(t *testing.T) {
	for in, want := range map[string]bool{
		"a.yml": true, "ci/a.YAML": true, "ci/.yml": false, "ci": false, "a.yml/": true,
		"a.txt": false, "a.yml.txt": false, "x.yml\nb": true, ".yml": false, "a.ymlx": false,
	} {
		if got := yamlExtension.MatchString(rubyBasename(in)); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestMemsize(t *testing.T) {
	for n, want := range map[int]int64{0: 40, 15: 40, 16: 80, 55: 80, 56: 160, 135: 160, 136: 320, 295: 320, 296: 640, 614: 640, 615: 40, 1000: 40} {
		if got := rubyStringMemsize(n); got != want {
			t.Errorf("memsize(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestBlank(t *testing.T) {
	for _, tt := range []struct {
		n    *tree.Node
		want bool
	}{
		{nil, true}, {tree.NewNull(meta), true}, {tree.NewBool(false, meta), true},
		{tree.NewBool(true, meta), false}, {str(" \t\n"), true}, {str("x"), false},
		{mapOf(), true}, {tree.NewSeq(nil, meta), true}, {tree.NewInt(0, meta), false},
	} {
		if got := rubyBlank(tt.n); got != tt.want {
			t.Errorf("blank(%v) = %v", tt.n, got)
		}
	}
}

func TestBlobURL(t *testing.T) {
	got := CompatInstance.BlobURL("ci/a b#.yml")
	want := "http://localhost/gitlab-ci-tool/compat/-/blob/0123456789abcdef0123456789abcdef01234567/ci/a%20b%23.yml"
	if got != want {
		t.Errorf("got %s", got)
	}
}

func TestWildcardRegexp(t *testing.T) {
	files := []string{"a.yml", "ci/a.yml", "ci/b/c.yml", "ci/x.yaml", "cia.yml", "d/ci/a.yml"}
	for pattern, want := range map[string]string{
		"ci/*.yml":    "ci/a.yml",
		"ci/**.yml":   "ci/a.yml ci/b/c.yml",
		"**/a.yml":    "a.yml ci/a.yml d/ci/a.yml",
		"ci/**/*.yml": "ci/a.yml ci/b/c.yml",
		"ci*.yml":     "cia.yml",
		"c?/*.yml":    "",
		"*":           "a.yml cia.yml",
	} {
		got, err := matchWildcard(pattern, files)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s matched %q, want %q", pattern, got, want)
		}
	}
}
