package compat

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateLocks = flag.Bool("update-locks", false, "rewrite the lockfile members of the cases that have an external.yaml")

// TestCaseLocks fails when a case's committed lockfile and store objects
// differ from what GenerateLock makes of its external.yaml. Regenerate with
//
//	go test ./internal/compat -run TestCaseLocks -update-locks
func TestCaseLocks(t *testing.T) {
	opts, err := DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	pinData, err := os.ReadFile(opts.PinFile)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := ParsePin(string(pinData))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(opts.Root, "*", "*.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		c, err := ParseCase(string(data), pin)
		if err != nil {
			continue // a broken case is the replay's failure
		}
		rel, _ := filepath.Rel(opts.Root, file)
		t.Run(rel, func(t *testing.T) {
			want, err := c.GenerateLock()
			if err != nil {
				t.Fatal(err)
			}
			if c.External == "" {
				if len(want) > 0 {
					t.Fatal("the case makes external requests: declare their world in an external.yaml (even an empty one)")
				}
				return
			}
			got, err := WithLock(string(data), want)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case got == string(data):
			case *updateLocks:
				if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			default:
				t.Error("the lockfile members differ from what external.yaml generates: run go test ./internal/compat -run TestCaseLocks -update-locks")
			}
		})
	}
}

func TestLockMembers(t *testing.T) {
	pin := Pin{Version: "19.7.0", Edition: "ee", Rubies: []string{"3.3.14"}}
	archive := "d\narea: a\nfeatures: [x]\nsource: hand-written\n" +
		"-- .gitlab-ci.yml --\ninclude:\n  - remote: https://example.com/a.yml\n" +
		"-- external.yaml --\nremote:\n  'https://example.com/a.yml':\n    body: |\n      a:\n        script: x\n"
	c, err := ParseCase(archive, pin)
	if err != nil {
		t.Fatal(err)
	}
	members, err := c.GenerateLock()
	if err != nil || len(members) != 2 || members[0].Name != ".gitlab-ci-tool.lock" {
		t.Fatalf("GenerateLock = %v, %v", members, err)
	}
	withLock, err := WithLock(archive, members)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := WithLock(withLock, members); again != withLock {
		t.Error("WithLock is not idempotent")
	}
	c, err = ParseCase(withLock, pin)
	if err != nil || len(c.Lock) != 2 || len(c.Files) != 1 {
		t.Fatalf("lock members are not kept apart from the repository files: %v %v %v", err, c.Lock, c.Files)
	}
	// The replay reads the committed lockfile: without it the include is not locked.
	if o := (LocalEngine{}).Run(c); o.Unsupported || o.Merged.Kind == 0 {
		t.Errorf("locked replay = %+v", o)
	}
	c.Lock = nil
	if o := (LocalEngine{}).Run(c); !o.Unsupported {
		t.Errorf("a replay without the lockfile still resolved the include: %+v", o)
	}
	noExternal := "d\narea: a\nfeatures: [x]\nsource: hand-written\n-- .gitlab-ci.yml --\nj: {script: x}\n-- .gitlab-ci-tool.lock --\n{}\n"
	if _, err := ParseCase(noExternal, pin); err == nil {
		t.Error("lock members without external.yaml were accepted")
	}
}
