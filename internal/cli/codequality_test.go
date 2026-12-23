package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type degradation struct {
	Description string `json:"description"`
	CheckName   string `json:"check_name"`
	Fingerprint string `json:"fingerprint"`
	Severity    string `json:"severity"`
	Location    struct {
		Path  string `json:"path"`
		Lines struct {
			Begin int `json:"begin"`
		} `json:"lines"`
	} `json:"location"`
}

// degradations runs check --format codequality in dir and checks every entry
// for the fields of GitLab's codeclimate.json and a severity GitLab knows.
func degradations(t *testing.T, dir string) []degradation {
	t.Helper()
	got := runIn(t, dir, "check", "--format", "codequality")
	var out []degradation
	if err := json.Unmarshal([]byte(got.stdout), &out); err != nil {
		t.Fatalf("%v\n%s", err, transcript(got))
	}
	seen := map[string]bool{}
	for _, d := range out {
		if d.Description == "" || d.CheckName == "" || d.Fingerprint == "" || d.Location.Path == "" || d.Location.Lines.Begin < 1 ||
			!slices.Contains([]string{"blocker", "critical", "major", "minor", "info"}, d.Severity) {
			t.Errorf("invalid degradation: %+v", d)
		}
		if seen[d.Fingerprint] {
			t.Errorf("repeated fingerprint: %+v", d) // GitLab keeps one of them
		}
		seen[d.Fingerprint] = true
	}
	return out
}

// TestCodeQualityFingerprint: a fingerprint survives a line added above its
// diagnostic, and two diagnostics that differ by their line only get two.
func TestCodeQualityFingerprint(t *testing.T) {
	const ci = "include: [{local: a.yml}, {local: a.yml}, {remote: \"https://example.com/x.yml\"}]\n"
	dir := writeCI(t, ci)
	write := func(a string) {
		if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(a), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const a = "job:\n  stage: nope\n  script: make\n"
	write(a)
	before := degradations(t, dir)
	write("# moved\n" + a)
	after := degradations(t, dir)
	if len(before) == 0 || len(before) != len(after) {
		t.Fatalf("%+v\n%+v", before, after)
	}
	moved := false
	for i := range before {
		if before[i].Fingerprint != after[i].Fingerprint {
			t.Errorf("fingerprint changed: %+v -> %+v", before[i], after[i])
		}
		moved = moved || before[i].Location != after[i].Location
	}
	if !moved {
		t.Errorf("no entry moved: %+v", after)
	}
}
