package source

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTemplateBundleCommit(t *testing.T) {
	pin, err := os.ReadFile("../../gitlab-pin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^commit: ([0-9a-f]{40})$`).FindSubmatch(pin)
	if m == nil || string(m[1]) != TemplateBundleCommit {
		t.Fatalf("bundle commit %s, pin %s", TemplateBundleCommit, m)
	}
}

func TestTemplateBundleFiles(t *testing.T) {
	n := 0
	_ = fs.WalkDir(templateFS, "templates", func(p string, d fs.DirEntry, _ error) error {
		if !d.IsDir() && strings.HasSuffix(p, TemplateSuffix) {
			n++
			if b, err := templateFS.ReadFile(p); err != nil || !utf8.Valid(b) {
				t.Errorf("%s is not valid UTF-8 (%v): the tool does not check such a file", p, err)
			}
		}
		return nil
	})
	if n != 134 {
		t.Errorf("%d templates in the bundle, want the 134 of the pin", n)
	}
	if _, err := templateFS.ReadFile("templates/LICENSE"); err != nil {
		t.Error("the bundle must carry GitLab's licence:", err)
	}
}

func TestFindTemplate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		found bool
		err   error
	}{
		{"Bash", true, nil},
		{"Jobs/Build", true, nil},
		{"SAST", true, nil}, // Security/SAST through include_categories_for_file
		{"Pages/Hugo", true, nil},
		{"Hugo", true, nil},           // the "Pages" category directory
		{"Android.latest", true, nil}, // the pattern is matched against the key, which has no trailing dot
		{"Verify/Browser-Performance", false, nil},
		{"Nope", false, nil},
		{"../Bash", false, ErrTemplatePathTraversal},
		{"Jobs/../Bash", false, ErrTemplatePathTraversal},
		{"Bash\nx", false, ErrTemplatePathTraversal},
		{"%2e%2e/Bash", false, ErrTemplatePathTraversal},     // decoded first
		{"%252e%252e/Bash", false, ErrTemplatePathTraversal}, // encoded twice
		{"%ff", false, ErrTemplatePathTraversal},             // not UTF-8 once decoded
		{"Ba%zzsh+%4", false, nil},                           // malformed escapes kept: no such template
		{"..+/Bash", false, nil},                             // "+" is a space: ".. /Bash" does not climb
	} {
		got, ok, err := FindTemplate(tc.name)
		if ok != tc.found || !errors.Is(err, tc.err) {
			t.Errorf("FindTemplate(%q) = found %v, err %v; want %v, %v", tc.name, ok, err, tc.found, tc.err)
		}
		if ok && !strings.HasPrefix(string(got), templateDescription+"\n") {
			t.Errorf("FindTemplate(%q) lacks the description line", tc.name)
		}
	}
}
