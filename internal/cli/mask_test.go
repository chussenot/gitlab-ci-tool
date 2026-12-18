package cli

import (
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// leakedForms are the forms of secret that must appear in no output: the
// value, its lowercase and uppercase, each also path- and query-escaped.
func leakedForms(secret string) []string {
	var forms []string
	for _, s := range []string{secret, strings.ToLower(secret), strings.ToUpper(secret)} {
		forms = append(forms, s, url.PathEscape(s), url.QueryEscape(s), (&url.URL{Path: s}).EscapedPath())
	}
	return forms
}

// leaks names the forms of secret text holds.
func leaks(secret, text string) []string {
	var found []string
	for _, f := range leakedForms(secret) {
		if strings.Contains(text, f) {
			found = append(found, f)
		}
	}
	return found
}

// TestMaskedValueNeverPrinted: for masked secrets of every shape and a masked
// variable in every include position, no command prints the value or a form
// derived from it (case-folded, percent-encoded), and no file the tool
// writes holds one. A value GitLab would refuse to mask is a usage error.
func TestMaskedValueNeverPrinted(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	secrets := []struct {
		name, value string
		maskable    bool // GitLab's Ci::Maskable::REGEX accepts it
	}{
		{"mixed-case", "S3cr3tV4lue99", true},
		{"base64", "Ab+/Cd9/ZZtop==", true},
		{"punctuation", "us3r@host:p.a~ss_w-rd", true},
		{"non-ascii", "pässwörd-Ünïcode", false},
		{"percent", "pct%41Secret99", false},
		{"short", "Q7", false},
	}
	positions := []struct{ name, include string }{
		{"remote-path", "  - remote: https://example.com/$TOKEN/ci.yml\n"},
		{"remote-query", "  - remote: https://example.com/ci?t=$TOKEN&f=a.yml\n"},
		{"project-path", "  - project: Grp/$TOKEN\n    file: a.yml\n"},
		{"project-ref", "  - project: grp/lib\n    ref: $TOKEN\n    file: a.yml\n"},
		{"project-file", "  - project: grp/lib\n    file: ci/$TOKEN.yml\n"},
		{"component", "  - component: gitlab.com/grp/$TOKEN/build@1.0.0\n"},
		{"local-missing", "  - local: ci/$TOKEN.yml\n"},
		{"local-found", "  - local: found/$TOKEN.yml\n"},
	}
	for _, sc := range secrets {
		for _, pos := range positions {
			t.Run(sc.name+"/"+pos.name, func(t *testing.T) {
				dir := writeCI(t, "include:\n"+pos.include+"job:\n  script: echo\n")
				found := filepath.Join(dir, "found", sc.value+".yml")
				if err := os.MkdirAll(filepath.Dir(found), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(found, []byte("inc:\n  script: echo inc\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				ctx, err := json.Marshal(map[string]any{"schema": "gitlab-ci-tool/context/v1",
					"variables": []map[string]any{{"key": "TOKEN", "value": sc.value, "masked": true}}})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "ctx.json"), ctx, 0o644); err != nil {
					t.Fatal(err)
				}
				for _, step := range []struct {
					args []string
					net  bool
				}{
					{[]string{"check"}, false},
					{[]string{"check", "--format", "json"}, false},
					{[]string{"check", "--format", "gitlab"}, false},
					{[]string{"includes"}, false},
					{[]string{"includes", "--format", "json"}, false},
					{[]string{"includes", "--format", "dot"}, false},
					{[]string{"dump", "--format", "json"}, false},
					{[]string{"dump", "--provenance"}, false},
					{[]string{"explain", "job.script"}, false},
					{[]string{"explain", "inc.script"}, false},
					{[]string{"trace", "--job", "inc"}, false},
					{[]string{"lock"}, false},
					{[]string{"lock", "--allow-network"}, true},
					{[]string{"check"}, false},
				} {
					env := Env{Version: "test"}
					if step.net {
						env.Transport = &countingTransport{}
					}
					got := runEnv(t, dir, env, append(step.args, "--context", "ctx.json")...)
					if l := leaks(sc.value, got.stdout+got.stderr); l != nil {
						t.Errorf("%s: output holds %q:\n%s", strings.Join(step.args, " "), l, transcript(got))
					}
					if !sc.maskable && (got.code != ExitUsage || !strings.Contains(got.stderr, "cannot be masked")) {
						t.Errorf("%s: a value GitLab cannot mask: want a usage error, got:\n%s", strings.Join(step.args, " "), transcript(got))
					}
				}
				err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() || d.Name() == "ctx.json" {
						return err
					}
					if l := leaks(sc.value, readFile(t, path)); l != nil {
						t.Errorf("%s holds %q", path, l)
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
