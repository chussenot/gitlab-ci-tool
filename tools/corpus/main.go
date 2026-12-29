// Command corpus checks real-world CI configurations that this repository does not hold.
// The manifest (testdata/corpus/sources.json) pins each source by URL and commit; the
// sources are fetched into a cache outside the repository and the built binary runs
// `check` twice on every entry file. It fails when a run crashes, when the two runs
// differ, or when a file's verdict is not the one the manifest records. The recorded
// verdict is the tool's own answer, not an oracle's.
//
//	mise run corpus -- [-cache DIR] [-update]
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
	"slices"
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
	Entries []entry  `json:"entries"`
}

// entry is one file to check and the answer expected of it.
type entry struct {
	Path string `json:"path"`
	outcome
}

type outcome struct {
	Verdict string `json:"verdict"` // one of verdicts
	// Code is the code of the first error diagnostic of an invalid file.
	Code string `json:"code,omitempty"`
}

func (o outcome) String() string { return strings.TrimSpace(o.Verdict + " " + o.Code) }

type manifest struct {
	Sources []source `json:"sources"`
}

var (
	sha  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	name = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	// crash is what a Go panic or a recovered one (TOOL002) prints. A panic exits 2,
	// which alone reads as "not checked".
	crash = regexp.MustCompile(`(?m)^(panic:|fatal error:)|\bTOOL002\b`)
	// firstError finds an error line of check's extended view: "  WHERE: error CODE: ...".
	firstError = regexp.MustCompile(`(?m)^  \S+: error ([A-Z]+[0-9]+):`)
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
			if !filepath.IsLocal(e.Path) || strings.HasPrefix(e.Path, "-") {
				return m, fmt.Errorf("%s: %s: entry %q is not a path in the source", path, s.Name, e.Path)
			}
			// An empty verdict is a new entry: it fails a run until -update records it.
			if e.Verdict != "" && !slices.Contains(verdicts[:], e.Verdict) {
				return m, fmt.Errorf("%s: %s: %s: unknown verdict %q", path, s.Name, e.Path, e.Verdict)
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

// waits are the pauses before the further tries of a git command that needs the network:
// gitlab.com refuses requests while it is busy. The sources of a run share them, so a host
// that stays down costs a run these pauses once.
var waits = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute}

func gitRetry(dir string, args ...string) error {
	for {
		_, err := git(dir, args...)
		if err == nil || len(waits) == 0 {
			return err
		}
		fmt.Fprintf(os.Stderr, "corpus: %v; next try in %s\n", err, waits[0])
		time.Sleep(waits[0])
		waits = waits[1:]
	}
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
		if err := gitRetry(dir, append(args, "origin", s.Commit)...); err != nil {
			return err
		}
	}
	// A sparse source fetches its files here.
	if err := gitRetry(dir, "checkout", "-q", "--force", "--detach", s.Commit); err != nil {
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

// judge runs check twice and returns the answer both gave. Exit 3 is an internal error
// here, as every entry file is one the manifest says exists.
func judge(bin, dir, path string) (outcome, error) {
	var first answer
	for i := range 2 {
		a, err := check(bin, dir, path, 5*time.Minute)
		if err != nil {
			return outcome{}, err
		}
		if a.code < 0 || a.code > 2 || crash.MatchString(a.output) {
			return outcome{}, fmt.Errorf("crash or internal error, exit %d:\n%s", a.code, tail(a.output))
		}
		if i == 1 && a != first {
			return outcome{}, fmt.Errorf("two runs differ: exit %d then %d\n--- first\n%s\n--- second\n%s",
				first.code, a.code, tail(first.output), tail(a.output))
		}
		first = a
	}
	o := outcome{Verdict: verdicts[first.code]}
	if first.code == 1 {
		if c := firstError.FindStringSubmatch(first.output); c != nil {
			o.Code = c[1]
		}
	}
	return o, nil
}

func tail(s string) string { return s[max(0, len(s)-4000):] }

var verdicts = [3]string{"valid", "invalid", "not-checked"}

// run checks every source and writes one line per file, then the summary table. It
// reports whether every file passed. With update it records each answer in m instead of
// comparing it.
func run(m manifest, bin, cache string, update bool, w io.Writer) bool {
	ok := true
	table := "| Source | Commit | Licence | Files | Valid | Invalid | Not checked | Changed | Failed |\n" +
		"|---|---|---|---:|---:|---:|---:|---:|---:|\n"
	for _, s := range m.Sources {
		var n [3]int
		changed, failed := 0, 0
		dir := filepath.Join(cache, s.Name)
		if err := fetch(s, dir); err != nil {
			fmt.Fprintf(w, "FAIL %s: fetch: %v\n", s.Name, err)
			failed, ok = len(s.Entries), false
		} else {
			for i, e := range s.Entries {
				got, err := judge(bin, dir, e.Path)
				if err != nil {
					fmt.Fprintf(w, "FAIL %s %s: %v\n", s.Name, e.Path, err)
					failed, ok = failed+1, false
					continue
				}
				n[slices.Index(verdicts[:], got.Verdict)]++
				switch {
				case update:
					s.Entries[i].outcome = got // shares m's array
				case got != e.outcome:
					fmt.Fprintf(w, "FAIL %s %s: expected %q, got %q\n", s.Name, e.Path, e.outcome, got)
					changed, ok = changed+1, false
					continue
				}
				fmt.Fprintf(w, "%s %s: %s\n", s.Name, e.Path, got)
			}
		}
		table += fmt.Sprintf("| %s | `%.12s` | %s | %d | %d | %d | %d | %d | %d |\n",
			s.Name, s.Commit, s.Licence, len(s.Entries), n[0], n[1], n[2], changed, failed)
	}
	fmt.Fprintf(w, "\n%s", table)
	return ok
}

func save(path string, m manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func main() {
	userCache, _ := os.UserCacheDir()
	manifestPath := flag.String("manifest", "testdata/corpus/sources.json", "the list of pinned sources")
	bin := flag.String("bin", "dist/gitlab-ci-tool", "the binary under test")
	cache := flag.String("cache", filepath.Join(userCache, "gitlab-ci-tool", "corpus"), "where sources are fetched; outside the repository")
	update := flag.Bool("update", false, "record each file's verdict in the manifest instead of comparing it; review the diff")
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
	// A run with a failure writes nothing: the manifest would be half from this run.
	if !run(m, *bin, *cache, *update, os.Stdout) {
		os.Exit(1)
	}
	if *update {
		if err := save(*manifestPath, m); err != nil {
			fmt.Fprintln(os.Stderr, "corpus:", err)
			os.Exit(1)
		}
	}
}
