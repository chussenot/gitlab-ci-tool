package extends

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const fixtureDir = "../../testdata/compat/extends"

// fixtures holds, for each recorded case of testdata/compat/extends, the
// configuration the include stage hands to extends (includes merged, keys in
// GitLab's order), written as JSON. The expected result is read from the
// case's recorded GitLab output.
var fixtures = map[string]struct {
	input string
	// entryError: the recorded error comes from a later stage (entry), so
	// extends reports nothing and the recorded merged result applies.
	entryError bool
	// check replaces the merged comparison for cases whose recorded merged
	// result is also after !reference resolution.
	check func(t *testing.T, out *tree.Node)
}{
	"across-included-files.txtar": {input: `{".base": {"script": ["base"], "image": "base"}, "job": {"extends": ".base"}}`},
	"array-replaced-not-merged.txtar": {input: `{".base": {"script": ["base1", "base2"], "before_script": ["prep"]},
		"job": {"extends": ".base", "script": ["job"]}}`},
	"base-is-not-a-hash.txtar":     {input: `{".base": "just-a-string", "job": {"extends": ".base", "script": "echo"}}`},
	"base-redefined-by-root.txtar": {input: `{".base": {"script": ["base"], "image": "root"}, "job": {"extends": ".base"}}`},
	"chain-three-levels.txtar": {input: `{
		".root": {"image": "root", "script": ["root"], "variables": {"R": "r", "LVL": "root"}},
		".mid": {"extends": ".root", "variables": {"M": "m", "LVL": "mid"}},
		"job": {"extends": ".mid", "variables": {"LVL": "job"}}}`},
	"circular-self.txtar": {input: `{".a": {"extends": ".a", "script": "echo"}, "job": {"extends": ".a"}}`},
	"circular-two.txtar":  {input: `{".a": {"extends": ".b", "script": "echo"}, ".b": {"extends": ".a"}, "job": {"extends": ".a"}}`},
	"deep-merge-hashes.txtar": {input: `{
		".base": {"script": "echo", "cache": {"key": "base", "paths": ["a"]}, "artifacts": {"name": "base", "expire_in": "1 day"}},
		"job": {"extends": ".base", "cache": {"paths": ["b"]}, "artifacts": {"name": "job"}}}`},
	"default-not-extendable-base.txtar": {input: `{"default": {"image": "d"}, "job": {"extends": "default", "script": "echo"}}`},
	"default-with-extends.txtar": {input: `{
		"default": {"image": "default-image", "tags": ["default"], "before_script": ["default-prep"]},
		".base": {"image": "base-image", "script": "echo"},
		"job": {"extends": ".base"}}`},
	"depth-10-allowed.txtar":  {input: levels(11)},
	"depth-11-rejected.txtar": {input: levels(12)},
	"empty-array.txtar":       {input: `{"job": {"extends": [], "script": "echo"}}`},
	"extends-with-reference-in-base.txtar": {
		input: `{".setup": {"script": ["setup"]}, ".base": {"script": [{"!reference": [".setup", "script"]}, "base"]}, "job": {"extends": ".base"}}`,
		check: func(t *testing.T, out *tree.Node) {
			if r := get(t, out, "job/script/0"); r.Kind() != tree.KindRef || !tree.Equal(r, get(t, out, ".base/script/0")) {
				t.Errorf("job.script[0] = %v, want the base's reference, unresolved", r)
			}
			if s := get(t, out, "job/script/1"); tree.KeyString(s) != "base" {
				t.Errorf("job.script[1] = %v", s)
			}
		},
	},
	"hidden-base-not-a-job.txtar": {input: `{".base": {"script": "echo"}, "job": {"extends": ".base"}}`},
	"include-chain-overrides-image.txtar": {input: `{
		".base-template": {"image": "alpine", "tags": ["docker"], "script": ["make"]},
		".go-template": {"extends": ".base-template"},
		"build": {"extends": ".go-template", "image": "golang:1.25"}}`},
	"included-job-extends-root-base.txtar": {input: `{"job": {"extends": ".base", "image": "from-include"}, ".base": {"script": ["base"]}}`},
	"job-overrides-base.txtar": {input: `{
		".base": {"script": ["base"], "image": "base-image", "tags": ["base"], "variables": {"FROM": "base", "KEEP": "base"}},
		"job": {"extends": ".base", "script": ["own"], "tags": ["own1", "own2"], "variables": {"FROM": "job", "EXTRA": "job"}}}`},
	"multiple-bases-order.txtar": {input: `{
		".a": {"script": ["a"], "image": "a", "variables": {"A": "a", "SHARED": "a"}},
		".b": {"script": ["b"], "variables": {"B": "b", "SHARED": "b"}},
		"job": {"extends": [".a", ".b"]}}`},
	"multiple-bases-reverse-order.txtar": {input: `{
		".a": {"script": ["a"], "image": "a", "variables": {"A": "a", "SHARED": "a"}},
		".b": {"script": ["b"], "variables": {"B": "b", "SHARED": "b"}},
		"job": {"extends": [".b", ".a"]}}`},
	"non-string-base-hash.txtar":          {input: `{".base": {"script": "echo"}, "job": {"extends": {"base": ".base"}}}`},
	"non-string-base-number.txtar":        {input: `{"job": {"extends": 1, "script": "echo"}}`},
	"null-extends.txtar":                  {input: `{"job": {"extends": null, "script": "echo"}}`},
	"null-in-job-replaces-base-key.txtar": {input: `{".base": {"script": "echo", "image": "base"}, "job": {"extends": ".base", "image": null}}`},
	"on-default-block.txtar": {
		input:      `{".base": {"image": "base"}, "default": {"extends": ".base"}, "job": {"script": "echo"}}`,
		entryError: true,
	},
	"on-top-level-variables.txtar": {input: `{".base": {"FOO": "bar"}, "variables": {"extends": ".base"}, "job": {"script": "echo"}}`},
	"reference-to-extending-job-key.txtar": {
		input: `{".base": {"script": ["from-base"]}, ".other": {"extends": ".base"}, "job": {"script": [{"!reference": [".other", "script"]}]}}`,
		check: func(t *testing.T, out *tree.Node) {
			equalValue(t, get(t, out, ".other"), (&builder{}).fromJSON(t, `{"script": ["from-base"], "extends": ".base"}`))
			if r := get(t, out, "job/script/0"); r.Kind() != tree.KindRef {
				t.Errorf("job.script[0] = %v, want a reference", r)
			}
		},
	},
	"single.txtar": {input: `{
		".base": {"script": ["base"], "image": "base-image", "tags": ["base"], "variables": {"FROM": "base", "KEEP": "base"}},
		"job": {"extends": ".base"}}`},
	"unknown-base-single.txtar": {input: `{"job": {"extends": ".missing", "script": "echo"}}`},
	"unknown-base.txtar":        {input: `{".base": {"script": "echo"}, "job": {"extends": [".base", ".nope"]}}`},
	"visible-base-job.txtar":    {input: `{"base": {"script": ["base"], "image": "base"}, "job": {"extends": "base"}}`},
}

// levels returns the depth fixtures' configuration: .l1 extends .l2 … .l(n-1)
// extends .l(n), .l(n) plain, then job extends .l1.
func levels(n int) string {
	var sb strings.Builder
	sb.WriteString("{")
	for i := 1; i < n; i++ {
		sb.WriteString(`".l` + strconv.Itoa(i) + `": {"extends": ".l` + strconv.Itoa(i+1) + `"}, `)
	}
	sb.WriteString(`".l` + strconv.Itoa(n) + `": {"script": "echo", "image": "deep"}, "job": {"extends": ".l1"}}`)
	return sb.String()
}

type recorded struct {
	Errors []string        `json:"errors"`
	Merged json.RawMessage `json:"merged"`
}

func readRecorded(t *testing.T, file string) recorded {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureDir, file))
	if err != nil {
		t.Fatal(err)
	}
	_, exp, ok := strings.Cut(string(data), "-- expected/gitlab-src@v19.7.0-ee.json --\n")
	if !ok {
		t.Fatalf("%s: no recorded result", file)
	}
	var r recorded
	if err := json.Unmarshal([]byte(exp), &r); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return r
}

func TestFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(fixtureDir, "*.txtar"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, f := range files {
		name := filepath.Base(f)
		t.Run(strings.TrimSuffix(name, ".txtar"), func(t *testing.T) {
			fx, ok := fixtures[name]
			if !ok {
				t.Fatalf("%s has no input in the fixtures table", name)
			}
			rec := readRecorded(t, name)
			b := &builder{}
			out, l := run(t, b.fromJSON(t, fx.input))

			wantErrs := rec.Errors
			if fx.entryError {
				wantErrs = []string{}
			}
			if got := gitlabErrors(l); !slices.Equal(got, wantErrs) {
				t.Fatalf("GitLab view %q, want %q", got, wantErrs)
			}
			if len(wantErrs) > 0 {
				return // GitLab's merged result is null
			}
			if l.Len() != 0 {
				t.Fatalf("extended view not empty: %v", l.All())
			}
			if fx.check != nil {
				fx.check(t, out)
				return
			}
			equalValue(t, out, b.fromJSON(t, string(rec.Merged)))
		})
	}
	for name := range fixtures {
		if _, err := os.Stat(filepath.Join(fixtureDir, name)); err != nil {
			t.Errorf("fixtures table names %s, which does not exist", name)
		}
	}
}
