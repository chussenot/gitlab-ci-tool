package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestExitCodes covers each class: 0, 1, 2 and 3, for the commands that can
// return it.
func TestExitCodes(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		args    []string
		want    int
	}{
		{"dump clean is 0", "threefile", []string{"dump"}, 0},
		{"includes clean is 0", "threefile", []string{"includes"}, 0},
		{"explain clean is 0", "threefile", []string{"explain", "build.image"}, 0},
		{"trace clean is 0", "threefile", []string{"trace", "--job", "build"}, 0},
		{"version is 0", "threefile", []string{"version"}, 0},
		{"help is 0", "threefile", []string{"help"}, 0},
		{"--help is 0", "threefile", []string{"--help"}, 0},
		{"dump --help is 0", "threefile", []string{"dump", "--help"}, 0},
		{"check clean is 2, never 0", "threefile", []string{"check"}, 2},
		{"check json clean is 2, never 0", "threefile", []string{"check", "--format", "json"}, 2},
		{"dump of a certain error is 1", "missing-include", []string{"dump"}, 1},
		{"check of a certain error is 1", "missing-include", []string{"check"}, 1},
		{"includes of a certain error is 1", "missing-include", []string{"includes"}, 1},
		{"syntax error is 1", "syntax-error", []string{"check"}, 1},
		{"unsupported include is 2", "template-include", []string{"dump"}, 2},
		{"uncertain error only is 2", "unsupported-remote", []string{"check"}, 2},
		{"unknown command is 3", "threefile", []string{"nope"}, 3},
		{"unknown flag is 3", "threefile", []string{"check", "--nope"}, 3},
		{"missing entry is 3", "threefile", []string{"check", "ci.yml"}, 3},
		{"explain of a missing path is 3", "threefile", []string{"explain", "build.imag"}, 3},
		{"two entries is 3", "threefile", []string{"check", "a.yml", "b.yml"}, 3},
		{"entry given twice is 3", "threefile", []string{"check", "-f", "a.yml", "b.yml"}, 3},
		{"version with an argument is 3", "threefile", []string{"version", "x"}, 3},
		{"later stage is 3", "threefile", []string{"dump", "--stage", "normalized"}, 3},
		{"-C to a missing directory is 3", "threefile", []string{"check", "-C", "no/such/dir"}, 3},
		{"entry outside the root is 3", "threefile", []string{"check", "../x.yml"}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := runIn(t, fixture(tt.fixture), tt.args...)
			if got.code != tt.want {
				t.Errorf("exit = %d, want %d\n%s", got.code, tt.want, transcript(got))
			}
		})
	}
}

func TestCheckNeverReportsValid(t *testing.T) {
	for _, fx := range []string{"threefile", "local-chain", "references", "missing-include", "unsupported-remote", "syntax-error"} {
		for _, format := range []string{"text", "json"} {
			got := runIn(t, fixture(fx), "check", "--format", format)
			if got.code == 0 {
				t.Errorf("%s %s: exit 0", fx, format)
			}
			if !strings.Contains(got.stdout, "not implemented") && !strings.Contains(got.stdout, "not-implemented") {
				t.Errorf("%s %s: no mention that keyword validation is not implemented:\n%s", fx, format, got.stdout)
			}
			if strings.Contains(strings.ToLower(got.stdout), "is valid") {
				t.Errorf("%s %s: claims validity:\n%s", fx, format, got.stdout)
			}
		}
	}
}

// TestJSONSchema: every command's JSON output is an object with the schema
// field first.
func TestJSONSchema(t *testing.T) {
	cmds := [][]string{
		{"dump"}, {"dump", "--provenance"}, {"dump", "--stage", "loaded"}, {"includes"}, {"check"},
		{"explain", "build.image"}, {"trace", "--job", "build"}, {"where-used", ".gitlab-ci.yml"},
	}
	for _, args := range cmds {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			got := runIn(t, fixture("threefile"), append(append([]string{}, args...), "--format", "json")...)
			if !strings.HasPrefix(got.stdout, "{\n  \"schema\": \"gitlab-ci-tool/v1\",\n  \"command\": \""+args[0]+"\"") {
				t.Fatalf("envelope: %.120s", got.stdout)
			}
			if !json.Valid([]byte(got.stdout)) {
				t.Errorf("not valid JSON:\n%s", got.stdout)
			}
			if got.stderr != "" {
				t.Errorf("stderr in JSON mode: %q", got.stderr)
			}
		})
	}
}

// TestStdoutOnlyResult: in text mode diagnostics never reach standard output
// of the commands other than check.
func TestStdoutOnlyResult(t *testing.T) {
	got := runIn(t, fixture("unsupported-remote"), "dump")
	if got.stdout != "" || !strings.Contains(got.stderr, "TOOL001") {
		t.Errorf("stdout %q, stderr %q", got.stdout, got.stderr)
	}
}

func TestVersionUnchanged(t *testing.T) {
	got := runIn(t, fixture("threefile"), "version")
	if !strings.HasPrefix(got.stdout, "gitlab-ci-tool test\ngitlab 19.7.0-ee") {
		t.Errorf("version output: %q", got.stdout)
	}
}

// TestFlagsAfterArguments: flags may follow the positional arguments.
func TestFlagsAfterArguments(t *testing.T) {
	a := runIn(t, fixture("threefile"), "explain", "build.image", "--format", "json")
	b := runIn(t, fixture("threefile"), "explain", "--format", "json", "build.image")
	if a != b || a.code != 0 {
		t.Errorf("order of flags matters:\n%s\n%s", transcript(a), transcript(b))
	}
}

func TestLintModePrefix(t *testing.T) {
	pipeline := runIn(t, fixture("syntax-error"), "check")
	lint := runIn(t, fixture("syntax-error"), "check", "--mode", "lint")
	if !strings.Contains(pipeline.stdout, "error: `.gitlab-ci.yml`: ") {
		t.Errorf("pipeline mode lacks the file prefix:\n%s", pipeline.stdout)
	}
	if strings.Contains(strings.SplitN(lint.stdout, "\n\n", 2)[0], "`.gitlab-ci.yml`:") {
		t.Errorf("lint mode has the file prefix:\n%s", lint.stdout)
	}
}
