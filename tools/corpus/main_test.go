package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The committed manifest loads: every commit is full and every source has a licence.
func TestCommittedManifest(t *testing.T) {
	if _, err := load("../../testdata/corpus/sources.json"); err != nil {
		t.Fatal(err)
	}
}

// A local repository stands for a source and a shell script for the binary: no network.
func TestRun(t *testing.T) {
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
	for _, c := range []struct {
		name, script, commit, want string
		ok                         bool
	}{
		{"not checked", "echo ok; exit 2", head, "| 1 | 0 | 0 | 1 | 0 |", true},
		{"usage error", "exit 3", head, "crash or internal error, exit 3", false},
		{"panic", "echo 'panic: boom' >&2; exit 2", head, "crash or internal error", false},
		{"recovered panic", "echo 'error[TOOL002]'; exit 1", head, "crash or internal error", false},
		{"unstable", "echo x >>" + count + "; wc -l <" + count + "; exit 0", head, "two runs differ", false},
		{"missing commit", "exit 0", strings.Repeat("0", 40), "fetch:", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "bin")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+c.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			m := manifest{[]source{{Name: "s", URL: "file://" + origin, Commit: c.commit, Licence: "MIT", Entries: []string{"a.yml"}}}}
			if ok := run(m, bin, cache, &out); ok != c.ok || !strings.Contains(out.String(), c.want) {
				t.Fatalf("ok = %v, want %v with %q:\n%s", ok, c.ok, c.want, out.String())
			}
		})
	}
}
