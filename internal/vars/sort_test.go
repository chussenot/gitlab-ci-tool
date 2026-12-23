package vars

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
)

// TestRecordedSort replays GitLab's sort_and_expand_all, slugify and
// group_name (testdata/probe.rb).
func TestRecordedSort(t *testing.T) {
	raw, err := os.ReadFile("testdata/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Sort map[string]struct {
			In     [][]string `json:"in"`
			Errors *string    `json:"errors"`
			Out    [][]any    `json:"out"`
		} `json:"sort"`
		Names []struct{ In, Slug, Group string } `json:"names"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.Sort) == 0 || len(rec.Names) == 0 {
		t.Fatal("nothing recorded")
	}
	for name, want := range rec.Sort {
		var c Collection
		for _, v := range want.In {
			c = append(c, Variable{Key: v[0], Value: v[1], Raw: slices.Contains(v[2:], "raw"), File: slices.Contains(v[2:], "file")})
		}
		if name == "limit" { // too long to record
			c = Collection{{Key: "A", Value: strings.Repeat("a", 4_000_000)}, {Key: "B", Value: "$A$A"}, {Key: "C", Value: "$A"}}
		}
		got, msg := c.SortAndExpand()
		if (want.Errors == nil) != (msg == "") || want.Errors != nil && msg != *want.Errors {
			t.Errorf("%s: error %q, want %v", name, msg, want.Errors)
			continue
		}
		var out [][]any
		for _, v := range got {
			if name == "limit" {
				out = append(out, []any{v.Key, float64(len(v.Value))})
			} else {
				out = append(out, []any{v.Key, v.Value})
			}
		}
		a, _ := json.Marshal(out)
		b, _ := json.Marshal(want.Out)
		if string(a) != string(b) {
			t.Errorf("%s: %s, want %s", name, a, b)
		}
	}
	for _, n := range rec.Names {
		if got := evalctx.Slugify(n.In); got != n.Slug {
			t.Errorf("slugify(%q) = %q, want %q", n.In, got, n.Slug)
		}
		job := Builder{Context: push(t, "")}.Job(Job{Name: n.In}, nil)
		if v, _ := job.Get("CI_JOB_GROUP_NAME"); v.Value != n.Group {
			t.Errorf("group_name(%q) = %q, want %q", n.In, v.Value, n.Group)
		}
	}
}

func TestExpandUnknown(t *testing.T) {
	c := Collection{{Key: "M", Need: "variables"}, {Key: "A", Value: "x-$B"}, {Key: "B", Value: "$M"},
		{Key: "R", Value: "$M", Raw: true}, {Key: "U", Value: "$NOPE"}}
	out, _ := c.SortAndExpand()
	for name, unknown := range map[string]bool{"A": true, "B": true, "R": false, "U": false} {
		if v, _ := out.Get(name); (v.Need != "") != unknown {
			t.Errorf("%s: need %q, want unknown %v", name, v.Need, unknown)
		}
	}
}
