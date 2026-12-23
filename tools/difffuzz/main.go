// Command difffuzz is the differential fuzzer: it mutates the committed
// compatibility cases, records what GitLab's own code answers (the tier-1
// oracle, in batches), compares that with the tool's answer as the replay of
// internal/compat does, and writes each disagreement as a minimised case.
//
//	go run ./tools/difffuzz -seed 1 -count 5000
//
// Input n of a seed number is always the same bytes. The run ends after -count
// inputs or -duration, whichever comes first. It writes to -out:
//
//	summary.txt                     counts, and each divergence and group of refused inputs with its reason when known
//	<class>/<id>.txtar              the minimised input with GitLab's recording: a case, but for its header
//	<class>/<id>.txt                what differs, both answers, and the input it was found with
//	<class>/<id>.found.txtar        that input as it was found
//
// An input the oracle refuses has no recording: class gitlab-crash when GitLab's own code
// raised, refused otherwise.
//
// Exit status: 0 without an unknown divergence or crash of GitLab, 1 with one, 2 when the run
// itself failed. Either is known when known.txt lists its signature.
// How to read a run: docs/how-to/record-compatibility-fixtures.md.
//
// Standard library only. Run from the repository root (mise run difffuzz).
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

type fuzzer struct {
	pin    compat.Pin
	engine compat.Engine
	oracle oracle
	log    io.Writer
}

func (z *fuzzer) logf(format string, a ...any) { fmt.Fprintf(z.log, "difffuzz: "+format+"\n", a...) }

// finding is one divergence, or one group of refused inputs: every input with one signature.
type finding struct {
	verdict
	count   int
	seed, n uint64 // the smallest input that shows it
	from    string // the case that input was made from
	archive string // that input, recorded unless the oracle refused it
	minimal string
}

// report is the outcome of a run.
type report struct {
	seed       uint64
	inputs     int
	compared   int // the oracle answered
	valid      int // GitLab accepts
	syntax     int // GitLab reports a YAML syntax error
	syntaxSame int // and the tool gives the same text, at the same place
	syntaxSkip int // and the tool gives no answer
	notChecked map[string]int
	partial    int // inputs under notChecked
	refused    int // by the oracle
	unwritable int // the mutated file cannot be an archive member
	findings   []*finding
	took       time.Duration
}

type options struct {
	seed, first            uint64
	count, batch           int
	duration               time.Duration
	cases, out, known, pin string
	command                string
}

func main() {
	var o options
	flag.Uint64Var(&o.seed, "seed", 1, "seed number: the same number gives the same inputs")
	flag.Uint64Var(&o.first, "first", 0, "number of the first input")
	flag.IntVar(&o.count, "count", 0, "stop after this many inputs (0: no limit)")
	flag.DurationVar(&o.duration, "duration", 0, "start no batch after this long (0: no limit)")
	flag.IntVar(&o.batch, "batch", 1000, "inputs per oracle process")
	flag.StringVar(&o.cases, "cases", "testdata/compat", "the cases to mutate")
	flag.StringVar(&o.out, "out", "dist/difffuzz", "where to write the findings; what an earlier run wrote there is removed")
	flag.StringVar(&o.known, "known", "tools/difffuzz/known.txt", "the known divergences")
	flag.StringVar(&o.pin, "pin", "gitlab-pin.yaml", "the pinned GitLab version")
	flag.StringVar(&o.command, "oracle", "tools/oracle/oracle", "the oracle command, split at spaces; it must see the working directory")
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "difffuzz: unexpected argument", flag.Arg(0))
		os.Exit(2)
	}
	unknown, err := run(o, compat.LocalEngine{}, os.Stderr)
	switch {
	case err != nil:
		fmt.Fprintln(os.Stderr, "difffuzz:", err)
		os.Exit(2)
	case unknown > 0:
		os.Exit(1)
	}
}

// run is a whole run; unknown is the number of divergences and crashes of GitLab known.txt does not list.
func run(o options, engine compat.Engine, log io.Writer) (unknown int, err error) {
	if o.batch < 1 || o.count <= 0 && o.duration <= 0 || strings.TrimSpace(o.command) == "" {
		return 0, errors.New("give -count or -duration, a -batch of at least 1 and an -oracle")
	}
	reasons, err := readKnown(o.known)
	if err != nil {
		return 0, err
	}
	pinText, err := os.ReadFile(o.pin)
	if err != nil {
		return 0, err
	}
	pin, err := compat.ParsePin(string(pinText))
	if err != nil {
		return 0, err
	}
	seeds, err := readSeeds(o.cases, pin)
	if err != nil {
		return 0, err
	}
	for _, class := range append(slices.Clone(classes), "summary.txt") {
		if err := os.RemoveAll(filepath.Join(o.out, class)); err != nil {
			return 0, err
		}
	}
	z := &fuzzer{pin: pin, engine: engine, log: log,
		oracle: oracle{command: strings.Fields(o.command), dir: filepath.Join(o.out, "work"), timeout: 15 * time.Minute}}
	rep, err := z.fuzz(seeds, o)
	if err != nil {
		return 0, err
	}
	if err := z.minimize(rep.findings); err != nil {
		return 0, err
	}
	for _, f := range rep.findings {
		if err := writeFinding(o.out, f); err != nil {
			return 0, err
		}
		if reasons[f.signature] == "" && f.class != classRefused {
			unknown++
		}
	}
	summary := rep.summary(reasons)
	fmt.Fprint(log, summary)
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return 0, err
	}
	return unknown, os.WriteFile(filepath.Join(o.out, "summary.txt"), []byte(summary), 0o644)
}

func (z *fuzzer) fuzz(seeds []seedCase, o options) (*report, error) {
	rep := &report{seed: o.seed, notChecked: map[string]int{}}
	bySignature := map[string]*finding{}
	start := time.Now()
	for n := o.first; (o.count <= 0 || rep.inputs < o.count) && (o.duration <= 0 || time.Since(start) < o.duration); {
		var archives, from []string
		var ns []uint64
		size := o.batch
		if o.count > 0 {
			size = min(size, o.count-rep.inputs)
		}
		for ; size > 0; size-- {
			name, archive, ok := makeInput(seeds, o.seed, n)
			if ok {
				archives, from, ns = append(archives, archive), append(from, name), append(ns, n)
			} else {
				rep.unwritable++
			}
			n++
			rep.inputs++
		}
		recs, err := z.oracle.record(archives)
		if err != nil {
			return nil, err
		}
		for i, rec := range recs {
			v, err := z.verdictOf(archives[i], rec)
			if err != nil {
				return nil, fmt.Errorf("input %d of seed %d (from %s): %w", ns[i], o.seed, from[i], err)
			}
			if rec.refused == "" {
				rep.add(v)
			} else {
				rep.refused++
			}
			if v.class == "" {
				continue
			}
			f := bySignature[v.signature]
			if f == nil {
				f = &finding{}
				bySignature[v.signature] = f
			}
			f.count++
			if archive := cmp.Or(rec.archive, archives[i]); f.archive == "" || len(archive) < len(f.archive) {
				f.verdict, f.seed, f.n, f.from, f.archive = v, o.seed, ns[i], from[i], archive
			}
		}
		z.logf("%d inputs, %d findings, %s", rep.inputs, len(bySignature), time.Since(start).Round(time.Second))
	}
	rep.took = time.Since(start)
	for _, sig := range slices.Sorted(maps.Keys(bySignature)) {
		rep.findings = append(rep.findings, bySignature[sig])
	}
	return rep, nil
}

func (r *report) add(v verdict) {
	r.compared++
	if v.valid {
		r.valid++
	}
	if v.syntax {
		r.syntax++
		switch {
		case !v.compared:
			r.syntaxSkip++
		case v.class == "":
			r.syntaxSame++
		}
	}
	if v.class == "" && len(v.notChecked) > 0 {
		r.partial++
		for _, why := range v.notChecked {
			r.notChecked[why]++
		}
	}
}

func (r *report) summary(known map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "seed %d: %d inputs in %s\n", r.seed, r.inputs, r.took.Round(time.Second))
	fmt.Fprintf(&b, "compared: %d (GitLab says valid %d, invalid %d)\n", r.compared, r.valid, r.compared-r.valid)
	fmt.Fprintf(&b, "YAML syntax errors: %d, of which the tool gives the same text and position: %d, no answer: %d\n", r.syntax, r.syntaxSame, r.syntaxSkip)
	counts := func(title string, total int, m map[string]int) {
		fmt.Fprintf(&b, "%s: %d\n", title, total)
		keys := slices.Collect(maps.Keys(m))
		slices.SortFunc(keys, func(x, y string) int { return cmp.Or(cmp.Compare(m[y], m[x]), cmp.Compare(x, y)) })
		for _, k := range keys {
			fmt.Fprintf(&b, "  %6d  %s\n", m[k], k)
		}
	}
	counts("not checked, in whole or in part (an input counts under each reason)", r.partial, r.notChecked)
	var refused, divergences []*finding
	for _, f := range r.findings {
		if f.refusal() {
			refused = append(refused, f)
		} else {
			divergences = append(divergences, f)
		}
	}
	list := func(title string, total int, fs []*finding) {
		fmt.Fprintf(&b, "%s: %d\n", title, total)
		for _, f := range fs {
			state := "UNKNOWN"
			if why := known[f.signature]; why != "" {
				state = "known: " + why
			} else if f.class == classRefused {
				state = "no crash of GitLab: does not fail the run"
			}
			fmt.Fprintf(&b, "  %6d  %s\n          %s.txtar  %s\n", f.count, f.signature, f.path(), state)
		}
	}
	if r.unwritable > 0 {
		fmt.Fprintf(&b, "not sent, the mutated file cannot be an archive member: %d\n", r.unwritable)
	}
	list("refused by the oracle", r.refused, refused)
	list("divergences", len(divergences), divergences)
	return b.String()
}

// refusal: the oracle recorded nothing for these inputs.
func (f *finding) refusal() bool { return f.class == classCrash || f.class == classRefused }

// path is where the finding is written, without the extension.
func (f *finding) path() string {
	h := fnv.New32a()
	_, _ = io.WriteString(h, f.signature)
	return fmt.Sprintf("%s/%08x", f.class, h.Sum32())
}

func writeFinding(out string, f *finding) error {
	base := filepath.Join(out, filepath.FromSlash(f.path()))
	if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return err
	}
	text := fmt.Sprintf("class: %s\nsignature: %s\ninputs with it: %d\nfound: seed %d, input %d, from %s\n\nwhat differs, in the input as found:\n%s\n\nthe tool's answer:\n%s\nGitLab's answer:\n%s",
		f.class, f.signature, f.count, f.seed, f.n, f.from, strings.Join(f.mismatches, "\n"), f.tool, f.gitlab)
	for name, data := range map[string]string{".txt": text, ".txtar": f.minimal, ".found.txtar": f.archive} {
		if err := os.WriteFile(base+name, []byte(data), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// readSeeds reads every case, in path order.
func readSeeds(root string, pin compat.Pin) ([]seedCase, error) {
	var seeds []seedCase
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".txtar" {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		s, err := newSeed(filepath.ToSlash(p), string(data), pin)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		seeds = append(seeds, s)
		return nil
	})
	if err == nil && len(seeds) == 0 {
		err = fmt.Errorf("no case under %s", root)
	}
	return seeds, err
}

// readKnown reads the known divergences: a signature on a line, its reason on
// the next, indented; "#" starts a comment line. A missing reason is an error.
func readKnown(file string) (map[string]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	known, sig := map[string]string{}, ""
	for i, l := range strings.Split(string(data), "\n") {
		reason, indented := strings.CutPrefix(l, "  ")
		switch {
		case strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#"):
		case indented && sig != "":
			known[sig], sig = strings.TrimSpace(reason), ""
		case indented || sig != "" || known[l] != "":
			return nil, fmt.Errorf("%s:%d: want a signature, new, then its reason on the next line, indented", file, i+1)
		default:
			sig = l
		}
	}
	if sig != "" {
		return nil, fmt.Errorf("%s: %q has no reason", file, sig)
	}
	return known, nil
}
