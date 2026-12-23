// Command corpus checks real-world CI configurations that this repository does not hold.
// The manifest (testdata/corpus/sources.json) pins each source by URL and commit; the
// sources are fetched into a cache outside the repository and the built binary runs
// `check` twice on every entry file. It fails when a run crashes, or when the two runs
// differ. It does not say whether a file is valid: nothing here is an oracle for that.
//
//	mise run corpus -- [-cache DIR]
//
// Exit codes: 0 every file passed, 1 a failure, 2 bad flags or manifest.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type source struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Commit  string `json:"commit"`
	Licence string `json:"licence"` // SPDX identifier, as the source's repository states it
	// Sparse limits the checkout to these gitignore-style patterns; empty is the whole tree.
	Sparse  []string `json:"sparse,omitempty"`
	Entries []string `json:"entries"`
}

type manifest struct {
	Sources []source `json:"sources"`
}

var (
	sha  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	name = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	// crash is what a Go panic or a recovered one (TOOL002) prints. A panic exits 2,
	// which alone reads as "not checked".
	crash = regexp.MustCompile(`(?m)^(panic:|fatal error:)|\bTOOL002\b`)
)

func load(path string) (manifest, error) {
	var m manifest
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("%s: %w", path, err)
	}
	if len(m.Sources) == 0 {
		return m, fmt.Errorf("%s: no sources", path)
	}
	seen := map[string]bool{}
	for _, s := range m.Sources {
		switch {
		case !name.MatchString(s.Name) || seen[s.Name]:
			return m, fmt.Errorf("%s: bad or repeated name %q", path, s.Name)
		case s.URL == "" || strings.HasPrefix(s.URL, "-"):
			return m, fmt.Errorf("%s: %s: bad url", path, s.Name)
		case !sha.MatchString(s.Commit):
			return m, fmt.Errorf("%s: %s: commit must be 40 hex digits", path, s.Name)
		case s.Licence == "":
			return m, fmt.Errorf("%s: %s: no licence", path, s.Name)
		case len(s.Entries) == 0:
			return m, fmt.Errorf("%s: %s: no entries", path, s.Name)
		}
		seen[s.Name] = true
		for _, e := range s.Entries {
			if !filepath.IsLocal(e) || strings.HasPrefix(e, "-") {
				return m, fmt.Errorf("%s: %s: entry %q is not a path in the source", path, s.Name, e)
			}
		}
	}
	return m, nil
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errs.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// fetch leaves dir holding exactly s.Commit, fetching it only when the cache lacks it.
func fetch(s source, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// init and config are harmless to repeat on a cached repository.
	if _, err := git(dir, "init", "-q"); err != nil {
		return err
	}
	if _, err := git(dir, "config", "remote.origin.url", s.URL); err != nil {
		return err
	}
	if len(s.Sparse) > 0 {
		if _, err := git(dir, append([]string{"sparse-checkout", "set", "--no-cone", "--"}, s.Sparse...)...); err != nil {
			return err
		}
	}
	if _, err := git(dir, "cat-file", "-e", s.Commit+"^{commit}"); err != nil {
		args := []string{"fetch", "-q", "--depth=1", "--no-tags"}
		if len(s.Sparse) > 0 {
			args = append(args, "--filter=blob:none")
		}
		if _, err := git(dir, append(args, "origin", s.Commit)...); err != nil {
			return err
		}
	}
	if _, err := git(dir, "checkout", "-q", "--force", "--detach", s.Commit); err != nil {
		return err
	}
	if _, err := git(dir, "clean", "-q", "-ffdx"); err != nil {
		return err
	}
	head, err := git(dir, "rev-parse", "HEAD")
	if err == nil && head != s.Commit {
		err = fmt.Errorf("checked out %s, want %s", head, s.Commit)
	}
	return err
}

type answer struct {
	code   int
	output string // standard output and standard error
}

func check(bin, dir, entry string, timeout time.Duration) (answer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "check", "-C", dir, "-f", entry)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return answer{}, fmt.Errorf("no answer after %s", timeout)
	case err != nil && !errors.As(err, &exit):
		return answer{}, err
	}
	return answer{cmd.ProcessState.ExitCode(), out.String() + "--- stderr\n" + errs.String()}, nil
}

// judge runs check twice and returns the exit code both gave: 0, 1 or 2. Exit 3 is an
// internal error here, as every entry file is one the manifest says exists.
func judge(bin, dir, entry string) (int, error) {
	var first answer
	for i := range 2 {
		a, err := check(bin, dir, entry, 5*time.Minute)
		if err != nil {
			return 0, err
		}
		if a.code < 0 || a.code > 2 || crash.MatchString(a.output) {
			return 0, fmt.Errorf("crash or internal error, exit %d:\n%s", a.code, tail(a.output))
		}
		if i == 1 && a != first {
			return 0, fmt.Errorf("two runs differ: exit %d then %d\n--- first\n%s\n--- second\n%s",
				first.code, a.code, tail(first.output), tail(a.output))
		}
		first = a
	}
	return first.code, nil
}

func tail(s string) string { return s[max(0, len(s)-4000):] }

var verdicts = [3]string{"valid", "invalid", "not checked"}

// run checks every source and writes one line per file, then the summary table. It
// reports whether every file passed.
func run(m manifest, bin, cache string, w io.Writer) bool {
	ok := true
	table := "| Source | Commit | Licence | Files | Valid | Invalid | Not checked | Failed |\n" +
		"|---|---|---|---:|---:|---:|---:|---:|\n"
	for _, s := range m.Sources {
		var n [3]int
		failed := 0
		dir := filepath.Join(cache, s.Name)
		if err := fetch(s, dir); err != nil {
			fmt.Fprintf(w, "FAIL %s: fetch: %v\n", s.Name, err)
			failed, ok = len(s.Entries), false
		} else {
			for _, e := range s.Entries {
				code, err := judge(bin, dir, e)
				if err != nil {
					fmt.Fprintf(w, "FAIL %s %s: %v\n", s.Name, e, err)
					failed, ok = failed+1, false
					continue
				}
				n[code]++
				fmt.Fprintf(w, "%s %s: %s\n", s.Name, e, verdicts[code])
			}
		}
		table += fmt.Sprintf("| %s | `%.12s` | %s | %d | %d | %d | %d | %d |\n",
			s.Name, s.Commit, s.Licence, len(s.Entries), n[0], n[1], n[2], failed)
	}
	fmt.Fprintf(w, "\n%s", table)
	return ok
}

func main() {
	userCache, _ := os.UserCacheDir()
	manifestPath := flag.String("manifest", "testdata/corpus/sources.json", "the list of pinned sources")
	bin := flag.String("bin", "dist/gitlab-ci-tool", "the binary under test")
	cache := flag.String("cache", filepath.Join(userCache, "gitlab-ci-tool", "corpus"), "where sources are fetched; outside the repository")
	flag.Parse()
	m, err := load(*manifestPath)
	if err == nil {
		*bin, err = filepath.Abs(*bin)
	}
	if err == nil {
		_, err = os.Stat(*bin)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpus:", err)
		os.Exit(2)
	}
	if !run(m, *bin, *cache, os.Stdout) {
		os.Exit(1)
	}
}
