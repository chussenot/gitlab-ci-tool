package archtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// workflowError says why data is no GitHub workflow, "" when it parses to a
// map with jobs. GitHub reports a file it cannot parse on its own site only,
// and never runs it.
func workflowError(data []byte) string {
	doc, diags := yamlx.LoadDocument(data, yamlx.Options{})
	for _, d := range diags {
		if d.IsError() {
			return d.Message
		}
	}
	if doc == nil {
		return "not a map"
	}
	if _, ok := doc.Map().Get("jobs"); !ok {
		return "no jobs"
	}
	return ""
}

func TestWorkflowsParse(t *testing.T) {
	files, err := filepath.Glob("../../.github/workflows/*.y*ml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflow found: %v", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if why := workflowError(data); why != "" {
			t.Errorf("%s: %s", f, why)
		}
	}
	// The mistake that kept oracle-recheck.yml from ever running.
	if workflowError([]byte("jobs:\n  a:\n    steps:\n      - run: grep -qx 'ruby: \"3\"' f\n")) == "" {
		t.Error("a plain scalar holding \": \" is accepted")
	}
}
