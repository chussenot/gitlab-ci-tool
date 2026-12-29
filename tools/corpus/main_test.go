package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func setWaits(t *testing.T, w ...time.Duration) {
	old := waits
	waits = w
	t.Cleanup(func() { waits = old })
}

// The committed manifest loads: every commit is full, every source has a licence and
// every entry a recorded verdict, with a code when it is invalid.
func TestCommittedManifest(t *testing.T) {
	m, err := load("../../testdata/corpus/sources.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Sources {
		for _, e := range s.Entries {
			if e.Verdict == "" || (e.Verdict == "invalid") != (e.Code != "") {
				t.Errorf("%s %s: recorded %q", s.Name, e.Path, e.outcome)
			}
		}
	}
}

// -update writes what the run got, and load reads it back.
func TestSaveLoad(t *testing.T) {
	m := manifest{[]source{{Name: "s", URL: "u", Commit: strings.Repeat("a", 40), Licence: "MIT",
		Entries: []entry{{"a.yml", outcome{"invalid", "KEY014"}}}}}}
	path := filepath.Join(t.TempDir(), "m.json")
	if err := save(path, m); err != nil {
		t.Fatal(err)
	}
	if got, err := load(path); err != nil || !reflect.DeepEqual(got, m) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// A local repository stands for a source and a shell script for the binary: no network.
func TestRun(t *testing.T) {
	setWaits(t)
	origin := t.TempDir()
	if err := os.WriteFile(filepath.Join(origin, "a.yml"), []byte("a: {script: x}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "a.yml"},
		{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "a"},
	} {
		if _, err := git(origin, args...); err != nil {
			t.Fatal(err)
		}
	}
	head, err := git(origin, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	count := filepath.Join(t.TempDir(), "count")
	valid, notChecked := outcome{Verdict: "valid"}, outcome{Verdict: "not-checked"}
	invalid := outcome{"invalid", "KEY014"}
	const bad = "printf '  error: m\\n  -: warning KEY016: w\\n  a.yml:1:1: error KEY014: m\\n'; exit 1"
	for _, c := range []struct {
		name, script, commit string
		expected             outcome
		want                 string
		ok                   bool
	}{
		{"not checked", "echo ok; exit 2", head, notChecked, "| 1 | 0 | 0 | 1 | 0 | 0 |", true},
		{"same first error", bad, head, invalid, "a.yml: invalid KEY014", true},
		{"verdict changed", bad, head, valid, `expected "valid", got "invalid KEY014"`, false},
		{"code changed", bad, head, outcome{"invalid", "LOG001"}, `expected "invalid LOG001", got "invalid KEY014"`, false},
		{"not recorded", "exit 0", head, outcome{}, `expected "", got "valid"`, false},
		{"usage error", "exit 3", head, valid, "crash or internal error, exit 3", false},
		{"panic", "echo 'panic: boom' >&2; exit 2", head, notChecked, "crash or internal error", false},
		{"recovered panic", "echo 'error[TOOL002]'; exit 1", head, invalid, "crash or internal error", false},
		{"unstable", "echo x >>" + count + "; wc -l <" + count + "; exit 0", head, valid, "two runs differ", false},
		{"missing commit", "exit 0", strings.Repeat("0", 40), valid, "fetch:", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "bin")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+c.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			m := manifest{[]source{{Name: "s", URL: "file://" + origin, Commit: c.commit, Licence: "MIT",
				Entries: []entry{{"a.yml", c.expected}}}}}
			if ok := run(m, bin, cache, false, &out); ok != c.ok || !strings.Contains(out.String(), c.want) {
				t.Fatalf("ok = %v, want %v with %q:\n%s", ok, c.ok, c.want, out.String())
			}
			// With update the same answer is recorded and, unless the run failed, passes.
			if c.name == "verdict changed" {
				if !run(m, bin, cache, true, &out) || m.Sources[0].Entries[0].outcome != invalid {
					t.Fatalf("update recorded %q:\n%s", m.Sources[0].Entries[0].outcome, out.String())
				}
			}
		})
	}
}

// A git that fails twice stands for a busy host.
func TestGitRetry(t *testing.T) {
	bin := t.TempDir()
	const script = "#!/bin/sh\necho x >>\"$2/calls\"\n[ $(wc -l <\"$2/calls\") -gt 2 ] || { echo busy >&2; exit 128; }\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	setWaits(t, 1, 1, 1)
	if err := gitRetry(t.TempDir(), "fetch"); err != nil || len(waits) != 1 {
		t.Fatalf("err %v, %d pauses left, want none and 1", err, len(waits))
	}
	// The next command has one pause left, so two tries.
	if err := gitRetry(t.TempDir(), "fetch"); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("got %v, want the last error", err)
	}
}
