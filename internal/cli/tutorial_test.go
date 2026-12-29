package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// tutorialStep is one `$ gitlab-ci-tool ...` command of a page and the output
// the page shows for it.
type tutorialStep struct {
	dir     string // where the page's `$ cd DIR` lines have led, from its start
	line    int    // of the command in the page
	args    []string
	want    string
	status  string // what a following `$ echo $?` shows, "" when the page does not say
	command string
}

// tutorialSteps extracts the commands of the console blocks of a page: a line
// starting with "$ gitlab-ci-tool " is the command, up to a " # " comment, and
// the lines up to the next "$ " line or the end of the block are its output.
// "$ cd DIR" moves the commands after it. Other commands (git, export, mkdir)
// are the reader's setup, not the tool's.
func tutorialSteps(t *testing.T, page string) []tutorialStep {
	t.Helper()
	var steps []tutorialStep
	dir := "."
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
		case strings.HasPrefix(line, "$ cd "):
			flush()
			dir = filepath.Join(dir, strings.TrimPrefix(line, "$ cd "))
		case strings.HasPrefix(line, "$ "):
			flush()
			command, _, _ := strings.Cut(line, " # ")
			command = strings.TrimSpace(command)
			if rest, ok := strings.CutPrefix(command, "$ gitlab-ci-tool"); ok && (rest == "" || rest[0] == ' ') {
				cur = &tutorialStep{dir: dir, line: i + 1, args: strings.Fields(rest), command: command}
			}
		case cur != nil:
			cur.want += line + "\n"
		}
	}
	flush()
	return steps
}

// repoRoot and examples are absolute: the tests change the working directory.
var (
	repoRoot = filepath.Join(testdata, "..", "..", "..")
	examples = filepath.Join(repoRoot, "examples")
)

// TestTutorialFirstProvenance runs every command of the first-provenance
// tutorial on the threefile fixture, which the tutorial tells the reader to
// recreate, and fails when the documented output differs.
func TestTutorialFirstProvenance(t *testing.T) {
	// version, includes, dump, dump --provenance, explain, trace, check
	runPage(t, "docs/tutorials/first-provenance.md", fixture("threefile"), 7)
}

// TestTutorialFirstSimulation does the same for the first-simulation tutorial,
// whose page must also hold every file of its fixture as it is.
func TestTutorialFirstSimulation(t *testing.T) {
	// simulate on three contexts, explain --why-not
	page := runPage(t, "docs/tutorials/first-simulation.md", fixture("tutorial-simulate"), 4)
	showsFiles(t, page, fixture("tutorial-simulate"), ".gitlab-ci.yml", "push.json", "feature.json", "main.json")
}

// TestTutorialCommandTour runs the tour on examples/, from its first project:
// the page changes directory from one to the next.
func TestTutorialCommandTour(t *testing.T) {
	page := runPage(t, "docs/tutorials/command-tour.md", filepath.Join(examples, "01-check"), 16)
	showsFiles(t, page, examples,
		"01-check/.gitlab-ci.yml",
		"02-includes-and-extends/.gitlab-ci.yml", "02-includes-and-extends/ci/defaults.yml", "02-includes-and-extends/ci/deploy.yml",
		"03-external-includes/.gitlab-ci.yml",
		"04-simulate/.gitlab-ci.yml", "04-simulate/merge-request-incomplete.json", "04-simulate/merge-request.json",
		"05-diff/before.yml", "05-diff/after.yml",
		"06-in-ci/.gitlab-ci.yml")
}

// TestExamples runs the commands of the README.md of each example in the
// example itself.
func TestExamples(t *testing.T) {
	for name, commands := range map[string]int{
		"01-check":                8,
		"02-includes-and-extends": 10,
		"03-external-includes":    7,
		"04-simulate":             7,
		"05-diff":                 4,
		"06-in-ci":                3,
	} {
		runPage(t, "examples/"+name+"/README.md", filepath.Join(examples, name), commands)
	}
}

// TestExampleLockfile resolves the includes of examples/03-external-includes
// again, from the answers below, and fails when that would change the
// committed lockfile; -update writes it. The project and the host do not
// exist, so nobody can refresh the lockfile from the network.
func TestExampleLockfile(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "")
	const sha = "4f0c2b7d9e1a3c5f7b8d0e2a4c6f8091b3d5e7fa"
	net := &fakeNet{routes: map[string]string{
		"GET https://ci.example.com/notify.yml":                                 "notify:\n  stage: .post\n  script: [./notify.sh]\n",
		"GET " + api + "/projects/acme%2Fci-templates":                          `{"id":7,"path_with_namespace":"acme/ci-templates"}`,
		"GET " + api + "/projects/7/repository/commits/v2.3.0":                  `{"id":"` + sha + `"}`,
		"GET " + api + "/projects/7/repository/commits/" + sha:                  `{"id":"` + sha + `"}`,
		"GET " + api + "/projects/7/repository/files/deploy.yml/raw?ref=" + sha: ".deploy:\n  stage: deploy\n  image: alpine:3.22\n  script: [./deploy.sh]\n",
	}}
	dir := filepath.Join(examples, "03-external-includes")
	want := lock.FileName + ": 3 entries, unchanged\n"
	if *update {
		for _, name := range []string{lock.FileName, ".gitlab-ci-tool"} {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
		want = lock.FileName + ": 3 entries, written\n"
	} else {
		tmp := t.TempDir()
		if err := os.CopyFS(tmp, os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		dir = tmp
	}
	env := Env{Version: "v1.0.0", Transport: net, Now: func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }}
	if got := runEnv(t, dir, env, "lock", "--allow-network", "--update"); got.code != 0 || got.stdout+got.stderr != want {
		t.Errorf("lock exits %d and prints %q, want 0 and %q (run go test ./internal/cli -run TestExampleLockfile -update)",
			got.code, got.stderr+got.stdout, want)
	}
}

// showsFiles fails for each file of dir that the page does not hold whole, as
// the end of a code block.
func showsFiles(t *testing.T, page, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page, "\n"+string(data)+"```") {
			t.Errorf("the page does not show %s as it is", name)
		}
	}
}

// runPage runs the commands of a page (its path from the repository root) from
// dir and returns the page. It compares what each prints, standard error then
// standard output as a terminal shows them, and its exit code. A command shown
// without output or status must exit 0. None may use the network.
func runPage(t *testing.T, name, dir string, commands int) string {
	t.Helper()
	page, err := os.ReadFile(filepath.Join(repoRoot, name))
	if err != nil {
		t.Fatal(err)
	}
	steps := tutorialSteps(t, string(page))
	for _, st := range steps {
		t.Run(strings.ReplaceAll(strings.TrimPrefix(st.command, "$ "), " ", "_"), func(t *testing.T) {
			t.Chdir(filepath.Join(dir, st.dir))
			var out bytes.Buffer
			net := &countingTransport{}
			code := Main(st.args, nil, &out, &out, Env{Version: "v1.0.0", Transport: net})
			shown := strings.TrimSpace(st.want) != ""
			if got := out.String(); shown && got != st.want {
				t.Errorf("%s:%d: `%s` prints something else than the page shows:\n--- documented\n%s\n--- actual\n%s", name, st.line, st.command, st.want, got)
			}
			status := st.status
			if status == "" && !shown {
				status = "0"
			}
			if status != "" && status != strconv.Itoa(code) {
				t.Errorf("%s:%d: `%s` exits %d, the page shows %s", name, st.line, st.command, code, status)
			}
			if n := net.n.Load(); n != 0 {
				t.Errorf("%s:%d: `%s` sent %d requests", name, st.line, st.command, n)
			}
		})
	}
	if len(steps) != commands {
		t.Errorf("%s: ran %d commands, want %d", name, len(steps), commands)
	}
	return string(page)
}
