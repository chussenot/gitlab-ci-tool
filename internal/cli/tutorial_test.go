package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tutorialStep is one `$ gitlab-ci-tool ...` command of the tutorial and the
// output the tutorial shows for it.
type tutorialStep struct {
	line    int // of the command in the page
	args    []string
	want    string
	command string
}

// tutorialSteps extracts the commands of the console blocks of a page: a line
// starting with "$ gitlab-ci-tool " is the command, the lines up to the next
// "$ " line or the end of the block are its output. Other commands (mise,
// export, mkdir) are the reader's setup, not the tool's.
func tutorialSteps(t *testing.T, page string) []tutorialStep {
	t.Helper()
	var steps []tutorialStep
	inBlock := false
	var cur *tutorialStep
	flush := func() {
		if cur != nil {
			steps = append(steps, *cur)
			cur = nil
		}
	}
	for i, line := range strings.Split(page, "\n") {
		switch {
		case strings.HasPrefix(line, "```"):
			flush()
			inBlock = !inBlock && (line == "```console" || line == "```sh" || line == "```shell")
		case !inBlock:
		case strings.HasPrefix(line, "$ "):
			flush()
			if rest, ok := strings.CutPrefix(line, "$ gitlab-ci-tool"); ok && (rest == "" || rest[0] == ' ') {
				cur = &tutorialStep{line: i + 1, args: strings.Fields(rest), command: line}
			}
		case cur != nil:
			cur.want += line + "\n"
		}
	}
	flush()
	return steps
}

// TestTutorialFirstProvenance runs every command of the first-provenance
// tutorial on the threefile fixture, which the tutorial tells the reader to
// recreate, and fails when the documented output differs.
func TestTutorialFirstProvenance(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "..", "docs", "tutorials", "first-provenance.md"))
	if err != nil {
		t.Fatal(err)
	}
	steps := tutorialSteps(t, string(page))
	if len(steps) < 6 {
		t.Fatalf("found %d commands in the tutorial, want at least 6: the blocks are not in `$ command` + output form", len(steps))
	}
	ran := 0
	for _, st := range steps {
		if strings.TrimSpace(st.want) == "" {
			continue // a command whose output the page does not show (version)
		}
		t.Run(strings.ReplaceAll(strings.TrimPrefix(st.command, "$ "), " ", "_"), func(t *testing.T) {
			t.Chdir(fixture("threefile"))
			var out, errb bytes.Buffer
			Main(st.args, nil, &out, &errb, Env{Version: "test"})
			if got := out.String(); got != st.want {
				t.Errorf("docs/tutorials/first-provenance.md:%d: `%s` prints something else than the tutorial shows:\n--- documented\n%s\n--- actual\n%s", st.line, st.command, st.want, got)
			}
		})
		ran++
	}
	if ran < 6 {
		t.Errorf("compared %d commands, want 6 (includes, dump, dump --provenance, explain, trace, check)", ran)
	}
}
