package cli

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var stageLine = regexp.MustCompile(`^((?:[ab]: )?)stage ([a-z]+) +\d+\.\d{3} ms +(\d+|-) nodes$`)

// TestDebugStages checks which stages --debug-stages lists, the shape of its
// lines and the node counts, and that the rest of the output is untouched. The
// times are not compared: they differ from run to run.
func TestDebugStages(t *testing.T) {
	all := []string{"loaded 5", "included 12", "extended 21", "referenced 21", "merged 21", "composed 31", "normalized 26", "logic 21"}
	sides := func(name string) (out []string) {
		for _, s := range all {
			out = append(out, name+": "+s)
		}
		return out
	}
	for _, c := range []struct {
		name, fixture string
		args, want    []string
	}{
		{"check", "threefile", []string{"check"}, all},
		{"check json", "threefile", []string{"check", "--format", "json"}, all},
		{"explain", "threefile", []string{"explain", "build.image"}, all[:6]},
		{"dump loaded", "threefile", []string{"dump", "--stage", "loaded"}, all[:1]},
		{"dump included", "threefile", []string{"dump", "--stage", "included"}, all[:2]},
		{"diff", "threefile", []string{"diff", ".gitlab-ci.yml", ".gitlab-ci.yml"}, append(sides("a"), sides("b")...)},
		{"injected", "injections", []string{"dump", "--stage", "injected", "--injections", "injections.json"},
			[]string{"loaded 10", "included 10", "extended 10", "referenced 10", "merged 12", "injected 19"}},
		{"invalid", "entry-error", []string{"check"}, nil},
		{"simulate", "context-simulate", []string{"simulate", "--context", "trigger-given.json", "-f", "payload.yml"}, nil},
		{"entry not loaded", "threefile", []string{"check", "nope.yml"}, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := fixture(c.fixture)
			plain, debug := runIn(t, dir, c.args...), runIn(t, dir, append(c.args, "--debug-stages")...)
			if plain.stdout != debug.stdout || plain.code != debug.code {
				t.Errorf("--debug-stages changed the result: exit %d, want %d; stdout:\n%s\nwant:\n%s", debug.code, plain.code, debug.stdout, plain.stdout)
			}
			got, rest := []string{}, ""
			for line := range strings.Lines(debug.stderr) {
				if m := stageLine.FindStringSubmatch(strings.TrimSuffix(line, "\n")); m != nil {
					got = append(got, m[1]+m[2]+" "+m[3])
				} else {
					rest += line
				}
			}
			if rest != plain.stderr {
				t.Errorf("the rest of stderr:\n%s\nwant:\n%s", rest, plain.stderr)
			}
			if c.want != nil && !slices.Equal(got, c.want) {
				t.Errorf("stages %q, want %q", got, c.want)
			}
			if c.want == nil && len(got) == 0 {
				t.Error("no stage line")
			}
			if c.name == "simulate" && got[len(got)-1] != "simulate -" {
				t.Errorf("last stage %q, want simulate", got[len(got)-1])
			}
		})
	}
}

// TestDebugStagesOnGoldenCases runs every golden case that analyses a
// configuration with the flag: standard output and the exit code do not change.
func TestDebugStagesOnGoldenCases(t *testing.T) {
	ran := 0
	for _, c := range goldenCases {
		if c.code == ExitUsage || len(c.args) == 0 || slices.Contains([]string{"version", "help", "--help", "--version", "-h", "-v"}, c.args[0]) {
			continue
		}
		ran++
		dir := fixture(c.fixture)
		// The flag goes first: after the command name, before its arguments.
		args := slices.Insert(slices.Clone(c.args), 1, "--debug-stages")
		plain, debug := runIn(t, dir, c.args...), runIn(t, dir, args...)
		if plain.stdout != debug.stdout || plain.code != debug.code {
			t.Errorf("%s: --debug-stages changed the result: exit %d, want %d", c.name, debug.code, plain.code)
		}
	}
	if ran == 0 {
		t.Fatal("no golden case ran")
	}
}
