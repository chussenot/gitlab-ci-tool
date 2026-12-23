package sanitize

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The expected texts are what GitLab's Rails helper answers
// (ActionController::Base.helpers.sanitize(s, tags: []), run on the pinned gems).
// TestSanitizeAsGitLab holds what the sanitizer of a GitLab 19.7.0-ee instance
// answered (ActionController::Base.helpers.sanitize(s, tags: []), asked on
// 2026-12-23): a message the tool reproduces is GitLab's, and testdata/sanitize.json
// says which ones it reproduces.
func TestSanitizeAsGitLab(t *testing.T) {
	raw, err := os.ReadFile("testdata/sanitize.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		In, GitLab string
		Tool       bool
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if got, ok := Sanitize(r.In); ok != r.Tool || ok && got != r.GitLab {
			t.Errorf("%q: %q %v, GitLab %q, reproduced %v", r.In, got, ok, r.GitLab, r.Tool)
		}
	}
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{
		"a && b": "a &amp;&amp; b", "a > b": "a &gt; b", "a < b": "a &lt; b", "a<1": "a&lt;1", "a <= b": "a &lt;= b", "<> x": "&lt;&gt; x",
		"(<unknown>): did not": "(): did not", "q \"d\" 'e' `f`": "q \"d\" 'e' `f`", "a\nb\tc": "a\nb\tc", "&copy 1": "&amp;copy 1", "é\u00a0&é": "é\u00a0&amp;é",
		"a\ufffeb\uffffc\U0001fffe": "abc\U0001fffe", "a<\ufffeb>": "a&lt;b&gt;", "&\ufffelt;": "&amp;lt;", // once the tags are found
		"a<b>&": "a&amp;", "<i>x</i>y": "xy", "</b>x": "x", "<b><i>y": "y",
		"x <a> y": "x  y", "<name>x": "x", "</foo >x": "x", "a<foo-bar />b": "ab", "a<b\n>c": "ac", "a<b ": "a", "a</foo": "a", "a<<b": "a&lt;", "<<unknown>b>": "&lt;b&gt;", "<1b>x": "&lt;1b&gt;x",
		"x &amp; y": "x &amp; y", "&#65;": "A", "&#X3C;b": "&lt;b", "&lt;b&gt;x": "&lt;b&gt;x", "&amp;lt;": "&amp;lt;", "&quot;": "\"", "&foo;": "&amp;foo;", "& amp;": "&amp; amp;", "&;": "&amp;;",
	} {
		if got, ok := Sanitize(in); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"<b c>", "a<b c", "<b<unknown>>", "a <!-- c --> d", "</ b>", "<b:c>", "x</body>y", "<HTML>x", "<script>&lt;", "&copy;", "&#233;", "&#0;", "&#;", "&#65", "a\x00b", "\xff", "<unk\ufffenown>", strings.Repeat("<b>", 256) + "x"} {
		if got, ok := Sanitize(in); ok {
			t.Errorf("%q: %q, want not reproduced", in, got)
		}
	}
}
