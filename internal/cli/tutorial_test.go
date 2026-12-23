package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// tutorialStep is one `$ gitlab-ci-tool ...` command of the tutorial and the
// output the tutorial shows for it.
type tutorialStep struct {
	line    int // of the command in the page
	args    []string
	want    string
	status  string // what a following `$ echo $?` shows, "" when the page does not say
	command string
}

// tutorialSteps extracts the commands of the console blocks of a page: a line
// starting with "$ gitlab-ci-tool " is the command, the lines up to the next
// "$ " line or the end of the block are its output. Other commands (mise,
// export, mkdir) are the reader's setup, not the tool's.
func tutorialSteps(t *testing.T, page string) []tutorialStep {
	t.Helper()
	var steps []tutorialStep
	inBlock, echo := false, false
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
		case line == "$ echo $?":
			flush()
			echo = true
		case echo:
			steps[len(steps)-1].status, echo = line, false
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
	// includes, dump, dump --provenance, explain, trace, check
	runTutorial(t, "first-provenance.md", "threefile", 6)
}

// TestTutorialFirstSimulation does the same for the first-simulation tutorial,
// whose page must also hold every file of its fixture as it is.
func TestTutorialFirstSimulation(t *testing.T) {
	// simulate on three contexts, explain --why-not
	page := runTutorial(t, "first-simulation.md", "tutorial-simulate", 4)
	for _, name := range []string{".gitlab-ci.yml", "push.json", "feature.json", "main.json"} {
		data, err := os.ReadFile(filepath.Join(fixture("tutorial-simulate"), name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page, "\n"+string(data)+"```") {
			t.Errorf("the tutorial does not show %s as the fixture holds it", name)
		}
	}
}

// runTutorial compares what each command of the page prints, standard error
// then standard output as a terminal shows them, and returns the page.
func runTutorial(t *testing.T, name, dir string, commands int) string {
	t.Helper()
	page, err := os.ReadFile(filepath.Join("..", "..", "docs", "tutorials", name))
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, st := range tutorialSteps(t, string(page)) {
		if strings.TrimSpace(st.want) == "" {
			continue // a command whose output the page does not show (version)
		}
		t.Run(strings.ReplaceAll(strings.TrimPrefix(st.command, "$ "), " ", "_"), func(t *testing.T) {
			t.Chdir(fixture(dir))
			var out bytes.Buffer
			code := Main(st.args, nil, &out, &out, Env{Version: "test"})
			if got := out.String(); got != st.want {
				t.Errorf("docs/tutorials/%s:%d: `%s` prints something else than the tutorial shows:\n--- documented\n%s\n--- actual\n%s", name, st.line, st.command, st.want, got)
			}
			if st.status != "" && st.status != strconv.Itoa(code) {
				t.Errorf("docs/tutorials/%s:%d: `%s` exits %d, the tutorial shows %s", name, st.line, st.command, code, st.status)
			}
		})
		ran++
	}
	if ran != commands {
		t.Errorf("%s: compared %d commands, want %d", name, ran, commands)
	}
	return string(page)
}
