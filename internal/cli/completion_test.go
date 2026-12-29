package cli

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func completionOf(t *testing.T, shell string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := Main([]string{"completion", shell}, nil, &out, &errb, Env{}); code != 0 {
		t.Fatalf("completion %s: exit %d: %s", shell, code, errb.String())
	}
	return out.String()
}

// TestCompletionTable keeps the hand-written table in step with the commands:
// it names each of them, and each flag it lists is one the command accepts.
func TestCompletionTable(t *testing.T) {
	table := map[string]compCmd{}
	for _, c := range completionTable() {
		table[c.name] = c
		for _, text := range append([]string{c.desc}, flagDescs(c)...) {
			if strings.ContainsAny(text, "'\"[]:$`\\") {
				t.Errorf("%s: %q holds a character the scripts do not quote", c.name, text)
			}
		}
	}
	if len(table) != len(commands)+1 || table["help"].name == "" {
		t.Errorf("the table has %d commands, want the %d of commands and help", len(table), len(commands))
	}
	for _, c := range commands {
		tc, ok := table[c.name]
		if !ok {
			t.Errorf("command %s is not in the completion table", c.name)
		}
		for _, f := range tc.flags {
			args := []string{c.name, f.dashed()}
			if f.arg != "" {
				args = append(args, "x")
			}
			var out, errb bytes.Buffer
			// -h after the flag: an unknown flag fails before the help is asked.
			if code := Main(append(args, "-h"), nil, &out, &errb, Env{}); code != 0 {
				t.Errorf("%s does not accept %s: %s", c.name, f.dashed(), strings.SplitN(errb.String(), "\n", 2)[0])
			}
		}
	}
}

func flagDescs(c compCmd) []string {
	var d []string
	for _, f := range c.flags {
		d = append(d, f.desc)
	}
	return d
}

func TestCompletionUsage(t *testing.T) {
	for _, args := range [][]string{{"completion"}, {"completion", "tcsh"}, {"completion", "bash", "zsh"}} {
		var out, errb bytes.Buffer
		if code := Main(args, nil, &out, &errb, Env{}); code != ExitUsage || out.Len() != 0 || !strings.Contains(errb.String(), "bash, zsh or fish") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), errb.String())
		}
	}
	if fish := completionOf(t, "fish"); !strings.Contains(fish, "-l stage -x -a 'loaded included") {
		t.Errorf("fish script does not complete --stage:\n%s", fish)
	}
}

// TestCompletionScripts runs the scripts in the shells found on PATH.
func TestCompletionScripts(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		if _, err := exec.LookPath(shell); err != nil {
			t.Logf("%s not on PATH: its script is not parsed", shell)
			continue
		}
		cmd := exec.Command(shell, "-n")
		cmd.Stdin = strings.NewReader(completionOf(t, shell))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s -n: %v\n%s", shell, err, out)
		}
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not on PATH")
	}
	for _, tc := range []struct{ words, want string }{
		{"che", "check"},
		{"dump --stage inc", "included"},
		{"check --format ''", "text json gitlab codequality"},
		{"lock --allow-n", "--allow-network"},
		{"dump --provenance --sta", "--stage"},
		{"completion ''", "bash zsh fish"},
		{"trace --job ''", ""},
		{"version ''", ""},
	} {
		script := completionOf(t, "bash") + "\nCOMP_WORDS=(gitlab-ci-tool " + tc.words + "); COMP_CWORD=$((${#COMP_WORDS[@]}-1)); _gitlab_ci_tool; echo \"${COMPREPLY[*]}\""
		out, err := exec.Command("bash", "-c", script).CombinedOutput()
		if got := strings.TrimSpace(string(out)); err != nil || got != tc.want {
			t.Errorf("bash completes %q with %q (%v), want %q", tc.words, got, err, tc.want)
		}
	}
}
