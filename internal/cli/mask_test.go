package cli

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// leakedForms are the forms of secret that must appear in no output, compared
// case-insensitively: the value, without its leading slashes, and each of
// its path segments of 4 characters or more, each also path- and
// query-escaped.
func leakedForms(secret string) []string {
	pieces := []string{secret, strings.TrimLeft(secret, "/")}
	for _, seg := range strings.Split(secret, "/") {
		if len(seg) >= 4 {
			pieces = append(pieces, seg)
		}
	}
	var forms []string
	for _, s := range pieces {
		forms = append(forms, s, url.PathEscape(s), url.QueryEscape(s), (&url.URL{Path: s}).EscapedPath())
	}
	return forms
}

// leaks names the forms of secret text holds.
func leaks(secret, text string) []string {
	var found []string
	text = strings.ToLower(text)
	for _, f := range leakedForms(secret) {
		if strings.Contains(text, strings.ToLower(f)) {
			found = append(found, f)
		}
	}
	return found
}

// recorder is a transport that records every request and answers from net
// (or refuses, when net is nil).
type recorder struct {
	net  http.RoundTripper
	mu   sync.Mutex
	urls []string
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.urls = append(r.urls, req.Method+" "+req.URL.String())
	r.mu.Unlock()
	if r.net == nil {
		return (&countingTransport{}).RoundTrip(req)
	}
	return r.net.RoundTrip(req)
}

// writeMaskedContext writes ctx.json into dir with the masked variables vs (name,
// value pairs).
func writeMaskedContext(t *testing.T, dir string, vs ...string) {
	t.Helper()
	writeMaskedFacts(t, dir, false, map[string]any{}, vs...)
}

// writeMaskedFacts is writeMaskedContext with other fields of the file, the
// variables raw when raw is set.
func writeMaskedFacts(t *testing.T, dir string, raw bool, fields map[string]any, vs ...string) {
	t.Helper()
	var list []map[string]any
	for i := 0; i+1 < len(vs); i += 2 {
		entry := map[string]any{"key": vs[i], "value": vs[i+1], "masked": true}
		if raw {
			entry["raw"] = true
		}
		list = append(list, entry)
	}
	fields["schema"], fields["variables"] = "gitlab-ci-tool/context/v1", list
	ctx, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ctx.json"), ctx, 0o644); err != nil {
		t.Fatal(err)
	}
}

// everyCommand runs every command on dir with ctx.json, rt as lock's
// transport, and returns the results by command line.
func everyCommand(t *testing.T, dir string, rt http.RoundTripper, extra ...[]string) map[string]result {
	t.Helper()
	steps := [][]string{
		{"check"}, {"check", "--format", "json"}, {"check", "--format", "gitlab"}, {"check", "--format", "codequality"},
		{"includes"}, {"includes", "--format", "json"}, {"includes", "--format", "dot"},
		{"dump", "--format", "json"}, {"dump", "--provenance"},
		{"explain", "job.script"}, {"explain", "inc.script"}, {"trace", "--job", "inc"},
		{"lock"}, {"lock", "--allow-network"}, {"check"},
	}
	out := map[string]result{}
	for _, args := range append(steps, extra...) {
		env := Env{Version: "test"}
		if len(args) > 1 && args[1] == "--allow-network" {
			env.Transport = rt
		}
		out[strings.Join(args, " ")] = runEnv(t, dir, env, append(args, "--context", "ctx.json")...)
	}
	return out
}

// noLeak fails when an output of runs, a file under dir but ctx.json, or a
// request rec received holds a form of a secret.
func noLeak(t *testing.T, dir string, runs map[string]result, rec *recorder, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		for cmd, got := range runs {
			if l := leaks(secret, got.stdout+got.stderr); l != nil {
				t.Errorf("%s: output holds %q:\n%s", cmd, l, transcript(got))
			}
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() == "ctx.json" || strings.HasSuffix(path, ".yml") {
				return err
			}
			if l := leaks(secret, readFile(t, path)); l != nil {
				t.Errorf("%s holds %q", path, l)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if rec != nil {
			if l := leaks(secret, strings.Join(rec.urls, "\n")); l != nil {
				t.Errorf("a request held %q: %q", l, rec.urls)
			}
		}
	}
}

// TestMaskedValueNeverPrinted: for masked secrets of every shape and a masked
// variable in every include position, no command prints the value or a form
// derived from it, and no file the tool writes holds one. An external include
// built from it is never requested (exit 2); a local one resolves. A value
// GitLab would refuse to mask is a usage error.
func TestMaskedValueNeverPrinted(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	secrets := []struct {
		name, value string
		maskable    bool // GitLab's Ci::Maskable accepts it
		raw         bool
	}{
		{"mixed-case", "S3cr3tV4lue99", true, false},
		{"base64", "Ab+/Cd9/ZZtop==", true, false},
		{"punctuation", "us3r:host@p.a~ss_w-rd", true, false},
		{"non-ascii", "pässwörd-Ünïcode", false, false},
		{"percent", "pct%41Secret99", false, false},
		{"short", "Q7", false, false},
		{"raw-non-ascii", "pässwörd-Ünïcode", true, true},
		{"raw-percent", "pct%41Secret99", true, true},
		{"raw-reference", "é$SECRETNAME", true, true},
		{"raw-quotes", rawQuotes, true, true},
		{"raw-short", "sécret1", false, true},
		{"raw-space", "sécret 99", false, true},
	}
	positions := []struct {
		name, include string
		external      bool
	}{
		{"remote-path", "  - remote: https://example.com/$TOKEN/ci.yml\n", true},
		{"remote-query", "  - remote: https://example.com/ci?t=$TOKEN&f=a.yml\n", true},
		{"project-path", "  - project: Grp/$TOKEN\n    file: a.yml\n", true},
		{"project-ref", "  - project: grp/lib\n    ref: $TOKEN\n    file: a.yml\n", true},
		{"project-file", "  - project: grp/lib\n    file: ci/$TOKEN.yml\n", true},
		{"component", "  - component: gitlab.com/grp/$TOKEN/build@1.0.0\n", true},
		{"local-missing", "  - local: ci/$TOKEN.yml\n", false},
		{"local-found", "  - local: found/$TOKEN.yml\n", false},
	}
	for _, sc := range secrets {
		for _, pos := range positions {
			t.Run(sc.name+"/"+pos.name, func(t *testing.T) {
				dir := writeCI(t, "include:\n"+pos.include+"job:\n  script: echo\n")
				writeFiles(t, dir, map[string]string{"found/" + sc.value + ".yml": "inc:\n  script: echo inc\n"})
				writeMaskedFacts(t, dir, sc.raw, map[string]any{}, "TOKEN", sc.value)
				rec := &recorder{}
				runs := everyCommand(t, dir, rec)
				noLeak(t, dir, runs, rec, sc.value, "SECRETNAME")
				for cmd, got := range runs {
					if !sc.maskable && (got.code != ExitUsage || !strings.Contains(got.stderr, "cannot be masked")) {
						t.Errorf("%s: a value GitLab cannot mask: want a usage error, got:\n%s", cmd, transcript(got))
					}
				}
				if !sc.maskable {
					return
				}
				if strings.HasPrefix(pos.name, "remote-") && len(sc.value) != utf8.RuneCountInString(sc.value) {
					// GitLab raises on a URL that is not ASCII (INC027).
					if got := runs["check"]; got.code != 1 || !strings.Contains(got.stdout, "INC027") || len(rec.urls) != 0 {
						t.Errorf("check: want INC027 and no request, got %q:\n%s", rec.urls, transcript(got))
					}
					return
				}
				if pos.external {
					if len(rec.urls) != 0 {
						t.Errorf("requests sent: %q", rec.urls)
					}
					for _, cmd := range []string{"check", "lock", "lock --allow-network"} {
						if got := runs[cmd]; got.code != 2 || !strings.Contains(got.stdout+got.stderr, "uses the masked variable TOKEN") {
							t.Errorf("%s: want exit 2 and the masked-variable TOOL001:\n%s", cmd, transcript(got))
						}
					}
					f, err := lock.Read(dir)
					if err != nil || f == nil || len(f.Entries) != 0 {
						t.Errorf("lockfile: %v, %v", f, err)
					}
				}
				if pos.name == "local-found" {
					if got := runs["trace --job inc"]; got.code != 0 {
						t.Errorf("the local include did not resolve:\n%s", transcript(got))
					}
				}
			})
		}
	}
}

// rawQuotes holds what the outputs escape: JSON, YAML, HTML, %q and inspect.
const rawQuotes = `é"q<S&d'V\k😀`

// TestMaskedRawValueWritten: a raw masked value the configuration holds too, as
// the text of a script, a rule, a stage, a job's name and an include, is in no
// output, text or JSON, whatever the output escapes in it, and JSON stays JSON.
func TestMaskedRawValueWritten(t *testing.T) {
	for _, value := range []string{"pässwörd-Ünïcode", "secreté1", rawQuotes, "\u00a0\u3000abéde\ufeff", "é\x01\x7fSecret", "\\\"Sécret\"\\", "éab\u2028qzvx\u2029z"} {
		quoted, err := json.Marshal(value) // YAML reads it as JSON does
		if err != nil {
			t.Fatal(err)
		}
		q := string(quoted[1 : len(quoted)-1])
		for name, ci := range map[string]string{
			"job":     "job:\n  script: \"echo " + q + "\"\n  rules:\n  - if: $TOKEN == \"x\" || $CI_COMMIT_BRANCH =~ $TOKEN\n  - changes: [\"" + q + "/*\", $TOKEN]\n  - exists: [\"" + q + "/*\"]\n  - when: always\n",
			"stage":   "job:\n  script: echo\n  stage: \"" + q + "\"\n",
			"extends": "job:\n  script: echo\n  extends: \"" + q + "\"\n",
			"key":     "\"" + q + "\": 5\njob:\n  script: echo\n",
			"local":   "include: [{local: \"" + q + ".yml\"}]\njob:\n  script: echo\n",
			"project": "include: [{project: \"g/" + q + "\", file: a.yml}]\njob:\n  script: echo\n",
			// GitLab raises when it masks the value in the message about this location.
			"binary": "include: [{local: !!binary w6kueW1s}]\njob:\n  script: echo\n",
		} {
			t.Run(name+"/"+value, func(t *testing.T) {
				dir := writeCI(t, ci)
				writeMaskedFacts(t, dir, true, map[string]any{"pipeline": map[string]any{"source": "push", "branch": "main"}, "changed_paths": []string{"a"}}, "TOKEN", value)
				rec := &recorder{}
				runs := everyCommand(t, dir, rec, []string{"simulate"}, []string{"simulate", "--format", "json"}, []string{"explain", "--why-not", "job"},
					[]string{"explain", "job.script", "--format", "json"}, []string{"explain", "job.rules"}, []string{"dump"},
					[]string{"dump", "--provenance", "--format", "json"}, []string{"where-used", ".gitlab-ci.yml"})
				noLeak(t, dir, runs, rec, quotedForms(value)...)
				if strings.Contains(value, "\u2028") { // YAML indents after the break
					noLeak(t, dir, runs, rec, "qzvx")
				}
				for cmd, got := range runs {
					if (cmd == "check" || strings.HasPrefix(cmd, "simulate")) && got.code == ExitUsage {
						t.Errorf("%s: a usage error:\n%s", cmd, transcript(got))
					}
					if strings.HasSuffix(cmd, "json") && !json.Valid([]byte(got.stdout)) {
						t.Errorf("%s: not JSON:\n%s", cmd, got.stdout)
					}
				}
			})
		}
	}
}

// TestMaskedProvenance: the derived forms three reviews found, one case each.
// An external include built from a masked variable is not requested, not
// locked and not checked (exit 2); a local one resolves, and every string
// about it is derived from its masked expansion. Identity checks compare the
// files, not their displays.
func TestMaskedProvenance(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	type want struct {
		check    int      // check's exit code after lock --allow-network
		contains []string // in check's output
		absent   []string // in no output
	}
	cases := []struct {
		name   string
		vars   []string // masked name, value pairs
		ci     string
		files  map[string]string
		routes map[string]string
		extra  [][]string
		want   want
	}{
		{name: "1-project-file-leading-slash", vars: []string{"TOKEN", "/ci/sEcretName.yml"},
			ci:     "include:\n  - project: grp/lib\n    file: $TOKEN\n",
			routes: map[string]string{"GET " + api + "/projects/grp%2Flib": `{"id":7,"path_with_namespace":"grp/lib"}`},
			want:   want{check: 2, contains: []string{"uses the masked variable TOKEN", `{"project":"grp/lib","file":"$TOKEN"}`}}},
		{name: "1-local-leading-slash", vars: []string{"TOKEN", "/ci/sEcretName.yml"},
			ci:   "include:\n  - local: $TOKEN\n",
			want: want{check: 1, contains: []string{"Local file `[MASKED]xxxxxxxxxx` does not exist!"}}},
		{name: "2-component-path", vars: []string{"TOKEN", "mygroup/secret-lib/build"},
			ci:   "include:\n  - component: gitlab.com/$TOKEN@1.0.0\n",
			want: want{check: 2, contains: []string{"uses the masked variable TOKEN"}}},
		{name: "3-project-canonical-case", vars: []string{"TOKEN", "secret-Proj99"},
			ci: "include:\n  - project: grp/$TOKEN\n    file: a.yml\n",
			routes: map[string]string{
				"GET " + api + "/projects/grp%2Fsecret-proj99":                       `{"id":7,"path_with_namespace":"Grp/Secret-proj99"}`,
				"GET " + api + "/projects/7/repository/commits/HEAD":                 `{"id":"` + shaV1 + `"}`,
				"GET " + api + "/projects/7/repository/commits/" + shaV1:             `{"id":"` + shaV1 + `"}`,
				"GET " + api + "/projects/7/repository/files/a.yml/raw?ref=" + shaV1: "lib:\n  script: echo\n"},
			want: want{check: 2, contains: []string{"uses the masked variable TOKEN"}}},
		{name: "4-local-directory-prefix", vars: []string{"TOKEN", "seCretA/seCretB"},
			ci: "include:\n  - local: ci/$TOKEN/a.yml\n", files: map[string]string{"ci/seCretA": "not a directory\n"},
			want: want{check: 1, contains: []string{"Local file `ci/[MASKED]xxxxxxx/a.yml` does not exist!"},
				absent: []string{"is not a directory"}}},
		// UrlSanitizer drops what precedes the last @: the value leaves a bad port.
		{name: "5-remote-bad-port", vars: []string{"TOKEN", "us3r@host:p.a~ss_w-rd"},
			ci:   "include:\n  - remote: https://example.com/$TOKEN/ci.yml\n",
			want: want{check: 1, contains: []string{"Remote file `https://example.com/[MASKED]xxxxxxxxxxxxx/ci.yml` does not have a valid address!"}}},
		{name: "5-remote-authority", vars: []string{"TOKEN", "secret-host.invalid"},
			ci:   "include:\n  - remote: https://$TOKEN/ci.yml\n",
			want: want{check: 2, contains: []string{"uses the masked variable TOKEN"}, absent: []string{"no such host"}}},
		{name: "6-nested-local-of-masked-project", vars: []string{"TOKEN", "Secret-proj99"},
			ci: "include:\n  - project: Grp/$TOKEN\n    file: a.yml\n",
			routes: map[string]string{
				"GET " + api + "/projects/grp%2Fsecret-proj99":                            `{"id":7,"path_with_namespace":"Grp/Secret-proj99"}`,
				"GET " + api + "/projects/7/repository/commits/HEAD":                      `{"id":"` + shaV1 + `"}`,
				"GET " + api + "/projects/7/repository/commits/" + shaV1:                  `{"id":"` + shaV1 + `"}`,
				"GET " + api + "/projects/7/repository/files/a.yml/raw?ref=" + shaV1:      "include: common.yml\nlib:\n  extends: .c\n",
				"GET " + api + "/projects/7/repository/files/common.yml/raw?ref=" + shaV1: ".c:\n  script: echo\n"},
			want: want{check: 2, contains: []string{"uses the masked variable TOKEN"}}},
		// A string entry is expanded twice: the second pass must not record a
		// piece of the value as the name of an unset variable.
		{name: "double-expansion-prefix-as-variable-name", vars: []string{"TOKEN", "sEcRetVal9-Zq7tail"},
			ci:   "include:\n  - $$TOKEN.yml\n",
			want: want{check: 1, absent: []string{"sEcRetVal9", "Zq7tail"}}},
		{name: "template-named-by-masked-variable", vars: []string{"TOKEN", "Jobs/Build.gitlab-ci.yml"},
			ci:   "include:\n  - template: $TOKEN\n",
			want: want{check: 2, contains: []string{"uses the masked variable TOKEN"}, absent: []string{"template [MASKED]"}}},
		{name: "wildcard-matches-show-the-pattern", vars: []string{"TOKEN", "/sEcretWild"},
			ci:    "include: ci$TOKEN/*.yml\n",
			files: map[string]string{"ci/sEcretWild/a.yml": "a:\n  script: echo\n", "ci/sEcretWild/b.yml": "b:\n  script: echo\n"},
			want:  want{check: 0, absent: []string{"LINT007"}}},
		{name: "low-equal-length-no-false-cycle", vars: []string{"A", "aaaaSecret1", "B", "bbbbSecret2"},
			ci: "include:\n  - local: $A.yml\n",
			files: map[string]string{"aaaaSecret1.yml": "include:\n  - local: $B.yml\na:\n  script: echo\n",
				"bbbbSecret2.yml": "b:\n  script: echo\n"},
			extra: [][]string{{"where-used", "aaaaSecret1.yml"}},
			want:  want{check: 0, absent: []string{"LINT006", "LINT007"}}},
		{name: "low-equal-length-no-false-duplicate", vars: []string{"A", "aaaaSecret1", "B", "bbbbSecret2"},
			ci:    "include:\n  - local: $A.yml\n  - local: $B.yml\n",
			files: map[string]string{"aaaaSecret1.yml": "a:\n  script: echo\n", "bbbbSecret2.yml": "b:\n  script: echo\n"},
			want:  want{check: 0, absent: []string{"LINT006", "LINT007"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeCI(t, tc.ci+"job:\n  script: echo\n")
			writeFiles(t, dir, tc.files)
			writeMaskedContext(t, dir, tc.vars...)
			net := &fakeNet{routes: tc.routes}
			rec := &recorder{net: net}
			runs := everyCommand(t, dir, rec, tc.extra...)
			var secrets []string
			for i := 1; i < len(tc.vars); i += 2 {
				secrets = append(secrets, tc.vars[i])
			}
			noLeak(t, dir, runs, rec, secrets...)
			if tc.want.check == 2 && len(rec.urls) != 0 {
				t.Errorf("requests sent: %q", rec.urls)
			}
			got := runs["check"]
			if got.code != tc.want.check {
				t.Errorf("check: exit %d, want %d:\n%s", got.code, tc.want.check, transcript(got))
			}
			for _, s := range tc.want.contains {
				if !strings.Contains(got.stdout+got.stderr, s) {
					t.Errorf("check: no %q in:\n%s", s, transcript(got))
				}
			}
			for cmd, r := range runs {
				for _, s := range tc.want.absent {
					if strings.Contains(r.stdout+r.stderr, s) {
						t.Errorf("%s: %q in:\n%s", cmd, s, transcript(r))
					}
				}
			}
			for _, args := range tc.extra {
				if r := runs[strings.Join(args, " ")]; r.code != 0 {
					t.Errorf("%s: exit %d:\n%s", strings.Join(args, " "), r.code, transcript(r))
				}
			}
		})
	}
}

// TestUnsetBesideMasked: LINT008 names the unset variables of a string
// include that holds a masked one too, whether the first or the second
// expansion reads them, and never a name a piece of the value went into.
func TestUnsetBesideMasked(t *testing.T) {
	const secret = "sEcRetVal9-Zq7tail"
	for _, tc := range []struct{ name, include, want string }{
		{"written", "$UNSET_X/$$TOKEN.yml", ": UNSET_X\n"},
		{"second-pass", "$A/$TOKEN.yml", ": UNSET_Y\n"},
		{"second-pass-joined-to-the-value", "$B$TOKEN.yml", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeCI(t, "include: [\""+tc.include+"\"]\njob:\n  script: echo\n")
			writeFiles(t, dir, map[string]string{"ctx.json": `{"schema": "gitlab-ci-tool/context/v1", "variables": [
				{"key": "TOKEN", "value": "` + secret + `", "masked": true},
				{"key": "A", "value": "$UNSET_Y"}, {"key": "B", "value": "$UN"}]}`})
			got := runIn(t, dir, "check", "--context", "ctx.json")
			if has := strings.Contains(got.stderr+got.stdout, "LINT008"); has != (tc.want != "") || !strings.Contains(got.stderr+got.stdout, tc.want) {
				t.Errorf("want LINT008 ending in %q:\n%s", tc.want, transcript(got))
			}
			noLeak(t, dir, map[string]result{"check": got}, nil, secret, "sEcRetVal9", "Zq7tail")
		})
	}
}

// TestMaskedValueWrittenLiterally: an include whose lock entry would hold a
// masked value written in the configuration itself, no variable in it, is
// neither requested nor locked: check and lock give one verdict (TOOL001,
// exit 2), with and without a lockfile, and the include beside it is locked.
func TestMaskedValueWrittenLiterally(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	const why = "the value of the masked variable NS appears literally in it"
	for _, tc := range []struct{ name, value, include, shown string }{
		{"project", "acme-group", "  - project: acme-group/proj\n    file: a.yml\n", `{"project":"[MASKED]xx/proj","file":"a.yml"}`},
		{"project-other-case", "acme-group", "  - project: Acme-Group/proj\n    file: a.yml\n", `{"project":"[MASKED]xx/proj","file":"a.yml"}`},
		{"project-ref", "acme-group", "  - project: grp/lib\n    ref: acme-group\n    file: a.yml\n", `"ref":"[MASKED]xx"`},
		{"remote", "acme-group", "  - remote: https://example.com/acme-group/a.yml\n", `{"remote":"https://example.com/[MASKED]xx/a.yml"}`},
		{"remote-escaped", "acme@group", "  - https://example.com/acme%40group/a.yml\n", "https://example.com/[MASKED]xx/a.yml"},
		{"component", "acme-group", "  - component: gitlab.com/acme-group/lib/build@1.0.0\n", `{"component":"gitlab.com/[MASKED]xx/lib/build@1.0.0"}`},
		{"template", "Jobs/Build", "  - template: Jobs/Build.gitlab-ci.yml\n", `{"template":"[MASKED]xx.gitlab-ci.yml"}`},
		// The value spans two keys: the message shows neither.
		{"across-keys", "lib@v1:a.yml", "  - project: grp/lib\n    ref: v1\n    file: a.yml\n", "project include: " + why},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeCI(t, "include:\n"+tc.include+"  - remote: https://example.com/ci.yml\njob:\n  script: echo\n")
			writeMaskedContext(t, dir, "NS", tc.value)
			rec := &recorder{net: lockNet()}
			runs := everyCommand(t, dir, rec, []string{"lock", "--allow-network", "--update"})
			noLeak(t, dir, runs, rec, tc.value)
			for _, u := range rec.urls {
				if u != "GET https://example.com/ci.yml" {
					t.Errorf("request sent: %s", u)
				}
			}
			for _, cmd := range []string{"check", "lock", "lock --allow-network", "lock --allow-network --update"} {
				got := runs[cmd]
				if out := got.stdout + got.stderr; got.code != 2 || !strings.Contains(out, why) || !strings.Contains(out, tc.shown) {
					t.Errorf("%s: want exit 2, %q and %q:\n%s", cmd, why, tc.shown, transcript(got))
				}
			}
			f, err := lock.Read(dir)
			if err != nil || f == nil || len(f.Entries) != 1 || f.Entries[0].Key != "remote https://example.com/ci.yml" {
				t.Errorf("lockfile: %v, %v", f, err)
			}
			if got := runIn(t, dir, "check", "--context", "ctx.json"); got.code != 2 || !strings.Contains(got.stdout+got.stderr, why) || strings.Contains(got.stdout+got.stderr, "SRC007") {
				t.Errorf("check with the lockfile:\n%s", transcript(got))
			}
		})
	}
}

// TestMaskedValueInTypeName: a masked value that is only part of the lock
// entry's type name refuses nothing.
func TestMaskedValueInTypeName(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	dir := writeCI(t, "include:\n  - project: Group/Lib\n    ref: v1\n    file: a.yml\n")
	writeMaskedContext(t, dir, "WORD", "project-")
	for _, args := range [][]string{{"lock", "--allow-network"}, {"check"}} {
		if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, append(args, "--context", "ctx.json")...); got.code != 0 {
			t.Errorf("%s:\n%s", args, transcript(got))
		}
	}
}

// TestMaskedValueInResolution: a value only the server's answer holds (the
// SHA here) is not locked either: the request is not resolved (SRC013).
func TestMaskedValueInResolution(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	dir := writeCI(t, "include:\n  - project: Group/Lib\n    ref: v1\n    file: a.yml\njob:\n  script: echo\n")
	writeMaskedContext(t, dir, "PIN", shaV1[:12])
	got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network", "--context", "ctx.json")
	if got.code != 2 || !strings.Contains(got.stderr, "SRC013") || !strings.Contains(got.stderr, "holds the value of a masked variable") {
		t.Errorf("lock:\n%s", transcript(got))
	}
	if f, err := lock.Read(dir); err != nil || f == nil || len(f.Entries) != 0 {
		t.Errorf("lockfile: %v, %v", f, err)
	}
	noLeak(t, dir, map[string]result{"lock": got}, nil, shaV1[:12])
}

// TestLockDropsMaskedKeys: plain lock drops an entry whose key holds the
// [MASKED] form an earlier build wrote (no request can match it) with its
// store object, and says so, in a run that cannot see or resolve every
// request too; such a run still keeps every real pin.
func TestLockDropsMaskedKeys(t *testing.T) {
	const good = "include:\n  - remote: https://example.com/ci.yml\njob:\n  script: echo\n"
	for _, tc := range []struct{ name, ci, state string }{
		{"complete", good, "1 entries, written"},
		{"incomplete", "include:\n  - remote: https://example.com/$TOKEN.yml\njob:\n  script: echo\n", "1 entries, written"},
		{"unresolved", "include:\n  - remote: https://example.com/other.yml\njob:\n  script: echo\n", "1 requests could not be resolved; the other entries and store objects are kept"},
	} {
		for _, damaged := range []bool{false, true} {
			if damaged && tc.name != "unresolved" {
				continue
			}
			t.Run(fmt.Sprintf("%s/damaged=%v", tc.name, damaged), func(t *testing.T) {
				dir := writeCI(t, good)
				writeMaskedContext(t, dir, "TOKEN", "sEcretName99")
				if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network", "--context", "ctx.json"); got.code != 0 {
					t.Fatalf("lock:\n%s", transcript(got))
				}
				f, err := lock.Read(dir)
				if err != nil {
					t.Fatal(err)
				}
				pin, pinned := *f.Entries[0], filepath.Join(dir, lock.StoreDir, strings.TrimPrefix(f.Entries[0].Digest, "sha256:"))
				const name = "[MASKED]xx.gitlab-ci.yml"
				body := []byte("old:\n  script: echo\n")
				old := &lock.Entry{Key: "template " + name, Type: lock.TypeTemplate, Request: lock.Template(name), Outcome: lock.Found,
					Resolved: map[string]string{"name": name, "path": name, "gitlab_version": f.GitLab.Version},
					Digest:   lock.Digest(body), Size: int64(len(body)), ResolvedAt: pin.ResolvedAt}
				f.Entries = append(f.Entries, old)
				if _, err := lock.Write(dir, f, nil, map[string][]byte{old.Digest: body}); err != nil {
					t.Fatal(err)
				}
				if damaged {
					writeFiles(t, dir, map[string]string{lock.StoreDir + "/" + filepath.Base(pinned): "altered"})
				}
				writeFiles(t, dir, map[string]string{".gitlab-ci.yml": tc.ci})
				got := runIn(t, dir, "lock", "--context", "ctx.json")
				if !strings.Contains(got.stdout, "dropped an entry no request can match: template "+name) || !strings.Contains(got.stdout, tc.state) {
					t.Errorf("lock: want the dropped entry and %q:\n%s", tc.state, transcript(got))
				}
				if want := map[bool]int{true: 0, false: 2}[tc.name == "complete"]; got.code != want {
					t.Errorf("lock: want exit %d:\n%s", want, transcript(got))
				}
				f, err = lock.Read(dir)
				if err != nil || len(f.Entries) != 1 || f.Entries[0].Key != pin.Key || f.Entries[0].Digest != pin.Digest {
					t.Errorf("lockfile: want the real pin only: %+v, %v", f, err)
				}
				if objs := storeObjects(t, dir); len(objs) != 1 || objs[0] != filepath.Base(pinned) {
					t.Errorf("store: %v", objs)
				}
			})
		}
	}
}

// TestLockDropsPinHoldingNewMaskedValue: an entry the previous lockfile
// holds for a location a masked value now appears in is not written again,
// scrubbed or not, and goes with its store object, alone and by name, when
// another request stays unresolved.
func TestLockDropsPinHoldingNewMaskedValue(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	dir := writeCI(t, "include:\n  - remote: https://example.com/ci.yml\njob:\n  script: echo\n")
	writeMaskedContext(t, dir, "NS", "acme-group")
	if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network", "--context", "ctx.json"); got.code != 0 {
		t.Fatalf("lock:\n%s", transcript(got))
	}
	writeMaskedContext(t, dir, "NS", "example.com") // the value is not in the context digest
	got := runIn(t, dir, "lock", "--context", "ctx.json")
	if f, err := lock.Read(dir); got.code != 2 || err != nil || len(f.Entries) != 0 {
		t.Errorf("want exit 2 and no entry: %+v, %v\n%s", f, err, transcript(got))
	}
	noLeak(t, dir, map[string]result{"lock": got}, nil, "example.com")

	const good = "include:\n  - remote: https://example.com/ci.yml\n  - template: Jobs/Build.gitlab-ci.yml\njob:\n  script: echo\n"
	for _, format := range []string{"text", "json"} {
		dir := writeCI(t, good)
		writeMaskedContext(t, dir, "NS", "acme-group")
		if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network", "--context", "ctx.json"); got.code != 0 {
			t.Fatalf("lock:\n%s", transcript(got))
		}
		writeMaskedContext(t, dir, "NS", "Jobs/Build")
		writeFiles(t, dir, map[string]string{".gitlab-ci.yml": strings.Replace(good, "job:", "  - remote: https://example.com/other.yml\njob:", 1)})
		got := runIn(t, dir, "lock", "--context", "ctx.json", "--format", format)
		f, err := lock.Read(dir)
		if got.code != 2 || err != nil || len(f.Entries) != 1 || f.Entries[0].Key != "remote https://example.com/ci.yml" {
			t.Errorf("want exit 2 and the remote pin only: %+v, %v\n%s", f, err, transcript(got))
		} else if objs := storeObjects(t, dir); len(objs) != 1 || "sha256:"+objs[0] != f.Entries[0].Digest {
			t.Errorf("store: %v", objs)
		}
		want := "dropped an entry no request can match: template [MASKED]"
		if format == "json" {
			want = "\"dropped\": [\n      \"template [MASKED]"
		}
		if !strings.Contains(got.stdout, want) {
			t.Errorf("want %q:\n%s", want, transcript(got))
		}
		noLeak(t, dir, map[string]result{"lock": got}, nil, "Jobs/Build")
	}
}

// TestLockMaskedValueWhenNotWriting: the two other runs that write no new
// lockfile. A certain configuration error still drops an entry that holds a
// value masked since, with its store object, and keeps the others; --locked
// on a stale lockfile writes nothing, and names each such entry in an error.
func TestLockMaskedValueWhenNotWriting(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	const good = "include:\n  - remote: https://example.com/ci.yml\n  - template: Jobs/Build.gitlab-ci.yml\njob:\n  script: echo\n"
	const left = "template [MASKED]xx.gitlab-ci.yml: no request can match this entry"
	for _, format := range []string{"text", "json"} {
		locked := func(t *testing.T) string {
			dir := writeCI(t, good)
			writeMaskedContext(t, dir, "NS", "acme-group")
			if got := runEnv(t, dir, Env{Version: "test", Transport: lockNet()}, "lock", "--allow-network", "--context", "ctx.json"); got.code != 0 {
				t.Fatalf("lock:\n%s", transcript(got))
			}
			return dir
		}
		for name, ci := range map[string]string{
			"syntax error":  "job: [\n",
			"include error": "include: ci.txt\njob:\n  script: echo\n",
		} {
			t.Run(name+"/"+format, func(t *testing.T) {
				dir := locked(t)
				writeFiles(t, dir, map[string]string{".gitlab-ci.yml": ci})
				before := readFile(t, filepath.Join(dir, lock.FileName))
				if got := runIn(t, dir, "lock", "--context", "ctx.json", "--format", format); got.code != 1 || readFile(t, filepath.Join(dir, lock.FileName)) != before {
					t.Errorf("nothing masked: want exit 1 and the lockfile untouched:\n%s", transcript(got))
				}
				writeMaskedContext(t, dir, "NS", "Jobs/Build")
				got := runIn(t, dir, "lock", "--context", "ctx.json", "--format", format)
				f, err := lock.Read(dir)
				if got.code != 1 || err != nil || len(f.Entries) != 1 || f.Entries[0].Key != "remote https://example.com/ci.yml" {
					t.Errorf("want exit 1 and the remote pin only: %+v, %v\n%s", f, err, transcript(got))
				} else if objs := storeObjects(t, dir); len(objs) != 1 || "sha256:"+objs[0] != f.Entries[0].Digest {
					t.Errorf("store: %v", objs)
				}
				want := "dropped an entry no request can match: template [MASKED]"
				if format == "json" {
					want = "\"dropped\": [\n      \"template [MASKED]"
				}
				if !strings.Contains(got.stdout, want) {
					t.Errorf("want %q:\n%s", want, transcript(got))
				}
				noLeak(t, dir, map[string]result{"lock": got}, nil, "Jobs/Build")
			})
		}
		t.Run("locked/"+format, func(t *testing.T) {
			dir := locked(t)
			before, objs := readFile(t, filepath.Join(dir, lock.FileName)), storeObjects(t, dir)
			writeMaskedContext(t, dir, "NS", "Jobs/Build", "NEW", "other-value") // a new variable: stale
			got := runIn(t, dir, "lock", "--locked", "--context", "ctx.json", "--format", format)
			out := got.stdout + got.stderr
			if got.code != 2 || !strings.Contains(out, "SRC010") || !strings.Contains(out, left) || strings.Contains(out, "https://example.com/ci.yml: no request") {
				t.Errorf("want exit 2 and an SRC010 for the template entry only:\n%s", transcript(got))
			}
			if readFile(t, filepath.Join(dir, lock.FileName)) != before || !slices.Equal(storeObjects(t, dir), objs) {
				t.Error("lock --locked wrote on a stale lockfile")
			}
			if l := leaks("Jobs/Build", out); l != nil {
				t.Errorf("output holds %q:\n%s", l, transcript(got))
			}
			// The command the error names removes the value.
			got = runIn(t, dir, "lock", "--context", "ctx.json", "--format", format)
			noLeak(t, dir, map[string]result{"lock": got}, nil, "Jobs/Build")
		})
	}
}

// TestMaskedValueInInput: an input whose value or key is a masked value written
// with JSON escapes shows it in no output, the lexeme included.
func TestMaskedValueInInput(t *testing.T) {
	const secret = "Ab+/Cd9/ZZtop=="
	dir := writeCI(t, "spec:\n  inputs:\n    s:\n    a: {type: array}\n---\njob:\n  script: $[[ inputs.s ]]\n  rules: $[[ inputs.a ]]\n")
	writeFiles(t, dir, map[string]string{"ctx.json": `{"schema": "gitlab-ci-tool/context/v1",
 "inputs": {"s": "Ab+\/Cd9\/ZZtop==", "a": [{"variables": {"Ab+\/Cd9\/ZZtop==": "\u0041b+/Cd9/ZZtop=="}}, {"when": "always"}]},
 "variables": [{"key": "TOKEN", "value": "` + secret + `", "masked": true}]}`})
	runs := everyCommand(t, dir, nil, []string{"explain", "job.script", "--format", "json"}, []string{"explain", "job.rules", "--format", "json"},
		[]string{"dump", "--stage", "merged", "--provenance", "--format", "json"}, []string{"where-used", "ctx.json"})
	for cmd, got := range runs {
		for _, form := range []string{secret, "ZZtop==", `Cd9\/`, `u0041b`} {
			if strings.Contains(got.stdout+got.stderr, form) {
				t.Errorf("%s: output holds %q:\n%s", cmd, form, transcript(got))
			}
		}
	}
	if got := runs["explain job.script"]; got.code != 0 || !strings.Contains(got.stdout, "written at  ctx.json:2:18") {
		t.Errorf("explain job.script:\n%s", transcript(got))
	}
}
