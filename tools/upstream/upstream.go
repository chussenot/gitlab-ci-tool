// Command upstream keeps docs/upstream-map.yaml honest: the map from Go files
// to the GitLab files they reproduce at the pinned commit (architecture.md §10).
//
//	upstream check [--gitlab DIR]       every mapped Go path and upstream file exists; every entry class of the pin is mapped or listed as unsupported
//	upstream diff --gitlab DIR OLD NEW  mapped upstream files changed between two commits
//	upstream diff --trees OLDDIR NEWDIR  the same between two source trees, without git
//
// It runs from anywhere inside the repository and uses the standard library only.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Source is one upstream file, with an optional 1-based inclusive line range.
type Source struct {
	Path       string
	From, To   int // 0 when no range
	declaredAt int
}

// Entry maps a Go file or package directory to upstream files.
type Entry struct {
	Go       string
	Note     string
	Upstream []Source
	line     int
}

// Map is the parsed docs/upstream-map.yaml.
type Map struct{ Entries []Entry }

// Pin is the parsed gitlab-pin.yaml.
type Pin struct{ Repository, Version, Commit string }

var (
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
	rangeRE  = regexp.MustCompile(`^([0-9]+)-([0-9]+)$`)
)

// unquote reads a plain or double/single-quoted scalar, dropping a trailing comment on plain ones.
func unquote(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("empty value")
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		if len(s) < 2 || s[len(s)-1] != q {
			// allow a trailing comment after the closing quote
			i := strings.IndexByte(s[1:], q)
			if i < 0 {
				return "", errors.New("unterminated quote")
			}
			rest := strings.TrimSpace(s[i+2:])
			if rest != "" && !strings.HasPrefix(rest, "#") {
				return "", errors.New("text after closing quote")
			}
			return s[1 : i+1], nil
		}
		return s[1 : len(s)-1], nil
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s, nil
}

func meaningful(line string) bool {
	t := strings.TrimSpace(line)
	return t != "" && !strings.HasPrefix(t, "#")
}

// ParsePin reads gitlab-pin.yaml: strict `key: value` lines, keys version, commit (and tag, edition, ruby, ignored here).
func ParsePin(r io.Reader) (Pin, error) {
	var p Pin
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if !meaningful(line) {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") {
			return p, fmt.Errorf("line %d: want `key: value`", n)
		}
		val, err := unquote(v)
		if err != nil {
			return p, fmt.Errorf("line %d: %w", n, err)
		}
		switch k {
		case "repository":
			p.Repository = val
		case "version":
			p.Version = val
		case "commit":
			p.Commit = val
		case "tag", "edition", "ruby":
			// owned by the oracle and internal/gitlabversion; not needed here
		default:
			return p, fmt.Errorf("line %d: unknown key %q", n, k)
		}
	}
	if !commitRE.MatchString(p.Commit) {
		return p, errors.New("commit: want a full 40-character lowercase SHA-1")
	}
	return p, sc.Err()
}

// ParseMap reads the strict YAML subset documented at the top of docs/upstream-map.yaml.
func ParseMap(r io.Reader) (*Map, error) {
	m := &Map{}
	sc := bufio.NewScanner(r)
	sawVersion, sawEntries := false, false
	var cur *Entry
	var src *Source
	flushSrc := func() error {
		if src == nil {
			return nil
		}
		if src.Path == "" {
			return fmt.Errorf("line %d: upstream item has no path", src.declaredAt)
		}
		cur.Upstream = append(cur.Upstream, *src)
		src = nil
		return nil
	}
	flushEntry := func() error {
		if cur == nil {
			return nil
		}
		if err := flushSrc(); err != nil {
			return err
		}
		if cur.Go == "" {
			return fmt.Errorf("line %d: entry has no go", cur.line)
		}
		if len(cur.Upstream) == 0 {
			return fmt.Errorf("line %d: entry %s has no upstream", cur.line, cur.Go)
		}
		m.Entries = append(m.Entries, *cur)
		cur = nil
		return nil
	}
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if strings.Contains(line, "\t") {
			return nil, fmt.Errorf("line %d: tabs are not allowed", n)
		}
		if !meaningful(line) {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		body := strings.TrimSpace(line)
		key, val, hasColon := strings.Cut(body, ":")
		switch {
		case indent == 0:
			if !hasColon {
				return nil, fmt.Errorf("line %d: want `key: value`", n)
			}
			switch key {
			case "version":
				v, err := unquote(val)
				if err != nil || v != "1" {
					return nil, fmt.Errorf("line %d: version must be 1", n)
				}
				sawVersion = true
			case "entries":
				sawEntries = true
				v := strings.TrimSpace(val)
				if i := strings.Index(v, "#"); i >= 0 {
					v = strings.TrimSpace(v[:i])
				}
				if v != "" && v != "[]" {
					return nil, fmt.Errorf("line %d: entries is a block list, or []", n)
				}
			default:
				return nil, fmt.Errorf("line %d: unknown top-level key %q", n, key)
			}
		case !sawEntries:
			return nil, fmt.Errorf("line %d: indented line before the entries key", n)
		case indent == 2 && strings.HasPrefix(body, "- go:"):
			if err := flushEntry(); err != nil {
				return nil, err
			}
			v, err := unquote(strings.TrimPrefix(body, "- go:"))
			if err != nil {
				return nil, fmt.Errorf("line %d: go: %w", n, err)
			}
			cur = &Entry{Go: v, line: n}
		case cur == nil:
			return nil, fmt.Errorf("line %d: expected `  - go: <path>`", n)
		case indent == 4 && hasColon && key == "note":
			v, err := unquote(val)
			if err != nil {
				return nil, fmt.Errorf("line %d: note: %w", n, err)
			}
			cur.Note = v
		case indent == 4 && body == "upstream:":
			// the list follows
		case indent == 6 && strings.HasPrefix(body, "- path:"):
			if err := flushSrc(); err != nil {
				return nil, err
			}
			v, err := unquote(strings.TrimPrefix(body, "- path:"))
			if err != nil {
				return nil, fmt.Errorf("line %d: path: %w", n, err)
			}
			src = &Source{Path: v, declaredAt: n}
		case indent == 8 && hasColon && key == "lines" && src != nil:
			v, err := unquote(val)
			mm := rangeRE.FindStringSubmatch(v)
			if err != nil || mm == nil {
				return nil, fmt.Errorf("line %d: lines: want FROM-TO", n)
			}
			src.From, _ = strconv.Atoi(mm[1])
			src.To, _ = strconv.Atoi(mm[2])
			if src.From < 1 || src.To < src.From {
				return nil, fmt.Errorf("line %d: lines: bad range %s", n, v)
			}
		default:
			return nil, fmt.Errorf("line %d: unexpected %q", n, body)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if err := flushEntry(); err != nil {
		return nil, err
	}
	if !sawVersion || !sawEntries {
		return nil, errors.New("want `version: 1` and `entries:`")
	}
	seen := map[string]int{}
	for _, e := range m.Entries {
		if l, dup := seen[e.Go]; dup {
			return nil, fmt.Errorf("line %d: %s is already mapped at line %d", e.line, e.Go, l)
		}
		seen[e.Go] = e.line
	}
	return m, nil
}

// UpstreamPaths is the sorted set of every mapped upstream path.
func (m *Map) UpstreamPaths() []string {
	set := map[string]bool{}
	for _, e := range m.Entries {
		for _, s := range e.Upstream {
			set[s.Path] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Covers reports whether the map lists upstream path for Go file goFile, either
// on an entry for the file itself or for a directory containing it.
func (m *Map) Covers(goFile, upstream string) bool {
	for _, e := range m.Entries {
		if e.Go != goFile && !strings.HasPrefix(goFile, strings.TrimSuffix(e.Go, "/")+"/") {
			continue
		}
		for _, s := range e.Upstream {
			if s.Path == upstream {
				return true
			}
		}
	}
	return false
}

// upstreamHeaderRE matches `// Upstream: lib/x.rb` or `// Upstream: lib/x.rb:10-20`.
var upstreamHeaderRE = regexp.MustCompile(`^//\s*Upstream:\s*(\S+?)(?::\d+-\d+)?\s*$`)

// Headers returns the GitLab paths named by `// Upstream:` comments that precede
// the package clause of a Go source.
func Headers(src []byte) []string {
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(src))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "package ") {
			break
		}
		if mm := upstreamHeaderRE.FindStringSubmatch(line); mm != nil {
			out = append(out, mm[1])
		}
	}
	return out
}

// UnmappedHeaders walks internal/ under root and returns "file: gitlab path"
// for every non-test Go file whose Upstream header the map does not list.
func UnmappedHeaders(root string, m *Map) ([]string, error) {
	var out []string
	base := filepath.Join(root, "internal")
	if _, err := os.Stat(base); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		for _, h := range Headers(src) {
			if !m.Covers(rel, h) {
				out = append(out, fmt.Sprintf("%s: // Upstream: %s is not in docs/upstream-map.yaml", rel, h))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func countLines(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n := bytes.Count(b, []byte("\n"))
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n, nil
}

// Check returns the problems found: mapped Go paths that do not exist, upstream
// files missing from the GitLab checkout (when gitlabDir is not empty), line
// ranges past the end of a file, an upstream under ee/, and unmapped Upstream
// headers (so a header naming ee/ fails either way).
func Check(root, gitlabDir string, m *Map) []string {
	var probs []string
	for _, e := range m.Entries {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(e.Go))); err != nil {
			probs = append(probs, fmt.Sprintf("map line %d: Go path %s does not exist", e.line, e.Go))
		}
		for _, s := range e.Upstream {
			if strings.HasPrefix(s.Path, "ee/") { // nothing is ported from ee/: cite the recording
				probs = append(probs, fmt.Sprintf("map line %d: %s: upstream %s is under ee/, which is never a source; name the recorded fixture in a note", s.declaredAt, e.Go, s.Path))
			}
		}
		if gitlabDir == "" {
			continue
		}
		for _, s := range e.Upstream {
			if gem, ok := strings.CutPrefix(s.Path, "gem:"); ok {
				probs = append(probs, checkGem(gitlabDir, e.Go, s, gem)...)
				continue
			}
			full := filepath.Join(gitlabDir, filepath.FromSlash(s.Path))
			if _, err := os.Stat(full); err != nil {
				probs = append(probs, fmt.Sprintf("map line %d: %s: upstream file %s not in %s", s.declaredAt, e.Go, s.Path, gitlabDir))
				continue
			}
			if s.To > 0 {
				if n, err := countLines(full); err == nil && s.To > n {
					probs = append(probs, fmt.Sprintf("map line %d: %s: lines %d-%d past the end of %s (%d lines)", s.declaredAt, e.Go, s.From, s.To, s.Path, n))
				}
			}
			// A mapped file that is not Go is a verbatim copy (a vendored schema).
			if !strings.HasSuffix(e.Go, ".go") && len(e.Upstream) == 1 {
				mine, err1 := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.Go)))
				theirs, err2 := os.ReadFile(full)
				if err1 == nil && err2 == nil && !bytes.Equal(mine, theirs) {
					probs = append(probs, fmt.Sprintf("map line %d: %s is not a verbatim copy of %s", e.line, e.Go, s.Path))
				}
			}
		}
	}
	if hs, err := UnmappedHeaders(root, m); err != nil {
		probs = append(probs, err.Error())
	} else {
		probs = append(probs, hs...)
	}
	return probs
}

// entryDirs are the directories of the pin that hold entry classes: CE's and
// the two EE ones (their file names only are read).
var entryDirs = []string{"lib/gitlab/ci/config/entry", "ee/lib/ee/gitlab/ci/config/entry", "ee/lib/gitlab/ci/config/entry"}

// Inventory checks the entry classes of the pin (architecture.md §10): every
// path of unsupported-entries.txt has a reason and is not also mapped, and,
// when gitlabDir is not empty, every entry file of the pin is mapped or listed
// there. Nothing is read from the files themselves.
func Inventory(root, gitlabDir string, m *Map) []string {
	const file = "tools/upstream/unsupported-entries.txt"
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return []string{err.Error()}
	}
	mapped := map[string]bool{}
	for _, p := range m.UpstreamPaths() {
		mapped[p] = true
	}
	var probs []string
	listed := map[string]bool{}
	for i, line := range strings.Split(string(data), "\n") {
		if !meaningful(line) {
			continue
		}
		path, reason, ok := strings.Cut(line, " | ")
		path = strings.TrimSpace(path)
		switch {
		case !ok || strings.TrimSpace(reason) == "":
			probs = append(probs, fmt.Sprintf("%s:%d: %q needs a reason after \" | \"", file, i+1, path))
		case mapped[path]:
			probs = append(probs, fmt.Sprintf("%s:%d: %s is ported (listed in docs/upstream-map.yaml): delete the line", file, i+1, path))
		}
		listed[path] = true
	}
	if gitlabDir == "" {
		return probs
	}
	found := map[string]bool{}
	for _, dir := range entryDirs {
		_ = filepath.WalkDir(filepath.Join(gitlabDir, filepath.FromSlash(dir)), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".rb") {
				rel, _ := filepath.Rel(gitlabDir, p)
				found[filepath.ToSlash(rel)] = true
			}
			return nil
		})
	}
	var missing []string
	for p := range found {
		if !mapped[p] && !listed[p] {
			missing = append(missing, p)
		}
	}
	sort.Strings(missing)
	for _, p := range missing {
		probs = append(probs, "entry class "+p+" is neither ported (docs/upstream-map.yaml) nor listed with a reason in "+file)
	}
	for p := range listed {
		if !found[p] {
			probs = append(probs, file+": "+p+" is not an entry file of "+gitlabDir)
		}
	}
	return probs
}

// ChangedFiles lists the mapped upstream files that differ between two commits of the checkout.
// gemRE is a gem file: gem:<name>-<version>/<path inside the gem>.
var gemRE = regexp.MustCompile(`^([A-Za-z0-9_.-]+)-([0-9][0-9A-Za-z.]*)/(\S+)$`)

// checkGem checks a gem:<name>-<version>/<path> source: the gem's files are
// not in the GitLab checkout, so what is checked is that GitLab's Gemfile.lock
// pins that version; the path itself is not read.
func checkGem(gitlabDir, goPath string, s Source, gem string) []string {
	mm := gemRE.FindStringSubmatch(gem)
	if mm == nil {
		return []string{fmt.Sprintf("map line %d: %s: %s is not gem:<name>-<version>/<path>", s.declaredAt, goPath, s.Path)}
	}
	lock, err := os.ReadFile(filepath.Join(gitlabDir, "Gemfile.lock"))
	if err != nil {
		return []string{fmt.Sprintf("map line %d: %s: %v", s.declaredAt, goPath, err)}
	}
	if !bytes.Contains(lock, []byte("\n    "+mm[1]+" ("+mm[2]+")\n")) {
		return []string{fmt.Sprintf("map line %d: %s: Gemfile.lock does not pin %s %s", s.declaredAt, goPath, mm[1], mm[2])}
	}
	return nil
}

func ChangedFiles(gitlabDir, oldRev, newRev string, m *Map) ([]string, error) {
	cmd := exec.Command("git", "-C", gitlabDir, "diff", "--name-only", oldRev, newRev)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	changed := map[string]bool{}
	for _, l := range strings.Split(string(raw), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			changed[l] = true
		}
	}
	var out []string
	for _, p := range m.UpstreamPaths() {
		if changed[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

// TreeDiff compares the mapped upstream files of two source trees, without git.
// Each line is "<status>\t<path>": changed, removed (in oldDir only), added (in
// newDir only) or absent (in neither, so not compared). A gem file is changed
// when newDir's Gemfile.lock no longer pins the mapped version.
func TreeDiff(oldDir, newDir string, m *Map) ([]string, error) {
	for _, d := range []string{oldDir, newDir} {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("%s is not a directory", d)
		}
	}
	var out []string
	for _, p := range m.UpstreamPaths() {
		if gem, ok := strings.CutPrefix(p, "gem:"); ok {
			if len(checkGem(newDir, "", Source{Path: p}, gem)) > 0 {
				out = append(out, "changed\t"+p)
			}
			continue
		}
		a, errA := os.ReadFile(filepath.Join(oldDir, filepath.FromSlash(p)))
		b, errB := os.ReadFile(filepath.Join(newDir, filepath.FromSlash(p)))
		for _, err := range []error{errA, errB} {
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
		switch {
		case errA != nil && errB != nil:
			out = append(out, "absent\t"+p)
		case errB != nil:
			out = append(out, "removed\t"+p)
		case errA != nil:
			out = append(out, "added\t"+p)
		case !bytes.Equal(a, b):
			out = append(out, "changed\t"+p)
		}
	}
	return out, nil
}

// findRoot walks up from the working directory to the directory holding go.mod.
func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found: run inside the repository")
		}
		dir = parent
	}
}

func loadMap(root string) (*Map, error) {
	f, err := os.Open(filepath.Join(root, "docs", "upstream-map.yaml"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	m, err := ParseMap(f)
	if err != nil {
		return nil, fmt.Errorf("docs/upstream-map.yaml: %w", err)
	}
	return m, nil
}

func loadPin(root string) (Pin, error) {
	f, err := os.Open(filepath.Join(root, "gitlab-pin.yaml"))
	if err != nil {
		return Pin{}, err
	}
	defer func() { _ = f.Close() }()
	p, err := ParsePin(f)
	if err != nil {
		return p, fmt.Errorf("gitlab-pin.yaml: %w", err)
	}
	return p, nil
}

const usage = `Usage:
  upstream check [--gitlab DIR]       verify docs/upstream-map.yaml against the repository and a GitLab checkout
  upstream diff --gitlab DIR OLD NEW  list mapped upstream files changed between two commits
  upstream diff --trees OLDDIR NEWDIR  list mapped upstream files that differ between two source trees
`

// parseFlags extracts --gitlab DIR (or --gitlab=DIR) and returns the positional arguments.
func parseFlags(args []string) (gitlab string, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--gitlab":
			if i+1 >= len(args) {
				return "", nil, errors.New("--gitlab needs a directory")
			}
			gitlab = args[i+1]
			i++
		case strings.HasPrefix(a, "--gitlab="):
			gitlab = strings.TrimPrefix(a, "--gitlab=")
		case strings.HasPrefix(a, "-"):
			return "", nil, fmt.Errorf("unknown flag %s", a)
		default:
			rest = append(rest, a)
		}
	}
	return gitlab, rest, nil
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	flags := args[1:]
	trees := len(flags) > 0 && args[0] == "diff" && flags[0] == "--trees"
	if trees {
		flags = flags[1:]
	}
	gitlab, rest, err := parseFlags(flags)
	if err != nil {
		fmt.Fprintf(stderr, "upstream: %v\n%s", err, usage)
		return 2
	}
	root, err := findRoot()
	if err != nil {
		fmt.Fprintf(stderr, "upstream: %v\n", err)
		return 1
	}
	m, err := loadMap(root)
	if err != nil {
		fmt.Fprintf(stderr, "upstream: %v\n", err)
		return 1
	}
	pin, err := loadPin(root)
	if err != nil {
		fmt.Fprintf(stderr, "upstream: %v\n", err)
		return 1
	}
	switch args[0] {
	case "check":
		if len(rest) != 0 {
			fmt.Fprint(stderr, usage)
			return 2
		}
		var probs []string
		if gitlab == "" {
			fmt.Fprintln(stdout, "upstream: no --gitlab checkout given: upstream files and line ranges NOT checked")
		} else {
			head, err := exec.Command("git", "-C", gitlab, "rev-parse", "HEAD").Output()
			if err != nil {
				fmt.Fprintf(stdout, "upstream: cannot read the checkout's HEAD (%v); pin %s not verified\n", err, pin.Commit)
			} else if got := strings.TrimSpace(string(head)); got != pin.Commit {
				probs = append(probs, fmt.Sprintf("checkout %s is at %s, not the pin %s of gitlab-pin.yaml", gitlab, got, pin.Commit))
			}
		}
		probs = append(probs, Check(root, gitlab, m)...)
		probs = append(probs, Inventory(root, gitlab, m)...)
		for _, p := range probs {
			fmt.Fprintln(stderr, "upstream: "+p)
		}
		if len(probs) > 0 {
			return 1
		}
		fmt.Fprintf(stdout, "upstream: %d entries ok (pin %s)\n", len(m.Entries), pin.Commit[:12])
		return 0
	case "diff":
		if trees && gitlab == "" && len(rest) == 2 {
			lines, err := TreeDiff(rest[0], rest[1], m)
			if err != nil {
				fmt.Fprintf(stderr, "upstream: %v\n", err)
				return 1
			}
			for _, l := range lines {
				fmt.Fprintln(stdout, l)
			}
			return 0
		}
		if trees || gitlab == "" || len(rest) != 2 {
			fmt.Fprint(stderr, usage)
			return 2
		}
		files, err := ChangedFiles(gitlab, rest[0], rest[1], m)
		if err != nil {
			fmt.Fprintf(stderr, "upstream: %v\n", err)
			return 1
		}
		for _, f := range files {
			fmt.Fprintln(stdout, f)
		}
		return 0
	}
	fmt.Fprint(stderr, usage)
	return 2
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
