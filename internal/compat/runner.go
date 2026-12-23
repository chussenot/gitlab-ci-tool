package compat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// Status is the outcome of one case.
type Status string

// The statuses of a case in the per-case results file.
const (
	StatusPass            Status = "pass"
	StatusFail            Status = "fail"
	StatusKnownDifference Status = "known-difference"
	StatusNotImplemented  Status = "not-implemented"
	StatusUnrecorded      Status = "unrecorded"
)

// CaseResult is one line of the results file the matrix generator reads.
type CaseResult struct {
	Case     string   `json:"case"`
	Area     string   `json:"area"`
	Features []string `json:"features"`
	// Valid is the recorded validity, null when the case is unrecorded: the
	// generator needs it to require a valid and an invalid case per feature.
	Valid  *bool  `json:"valid"`
	Status Status `json:"status"`
	// KnownDifference is the id of the known-differences entry, if any.
	KnownDifference string `json:"known_difference,omitempty"`
	// NotCompared, on a not-implemented case whose compared fields all
	// match, names the recorded fields the engine does not implement yet:
	// what stands between the case and a pass.
	NotCompared []string `json:"not_compared,omitempty"`
	// BlockedBy, on a not-implemented case, is why the engine did not claim
	// every field (Observed.Blocked): the TOOL feature ids it met, or a
	// reason of the engine adapter.
	BlockedBy []string `json:"blocked_by,omitempty"`
	Detail    string   `json:"detail,omitempty"`
	// DryRun marks a case of mode dry_run, whose recording holds a pipeline.
	DryRun bool `json:"dry_run,omitempty"`
}

// Report is the whole replay: the per-case results plus problems that belong
// to no single case (a stale known-differences entry).
type Report struct {
	Pin      Pin          `json:"pin"`
	Engine   string       `json:"engine"`
	Cases    []CaseResult `json:"cases"`
	Problems []string     `json:"problems,omitempty"`
}

// KnownDifference is one entry of known-differences.yaml.
type KnownDifference struct {
	Case    string // path relative to the cases root
	ID      string
	Reason  string
	Feature string
}

// Options says where the cases, the pin and the known differences are.
type Options struct {
	Root                 string // the cases directory, default <module>/testdata/compat
	PinFile              string // default <module>/gitlab-pin.yaml
	KnownDifferencesFile string // default <Root>/known-differences.yaml
	ResultsFile          string // where to write the per-case results; empty: nowhere
	RequireRecorded      bool   // an unrecorded case fails
	// Ruby is the Ruby of the pin the cases are replayed for: each case's
	// recording for it (Case.ForRuby). "" is the default Ruby.
	Ruby string
}

// DefaultOptions finds the module root from the test's working directory and
// reads COMPAT_RESULTS (the results file, relative to the module root) and
// COMPAT_REQUIRE_RECORDED=1.
func DefaultOptions() (Options, error) {
	dir, err := os.Getwd()
	if err != nil {
		return Options{}, err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return Options{}, errors.New("compat: no go.mod above the working directory")
		}
		dir = parent
	}
	o := Options{
		Root:                 filepath.Join(dir, "testdata", "compat"),
		PinFile:              filepath.Join(dir, "gitlab-pin.yaml"),
		KnownDifferencesFile: filepath.Join(dir, "testdata", "compat", "known-differences.yaml"),
		RequireRecorded:      os.Getenv("COMPAT_REQUIRE_RECORDED") == "1",
	}
	if r := os.Getenv("COMPAT_RESULTS"); r != "" {
		if !filepath.IsAbs(r) {
			r = filepath.Join(dir, r)
		}
		o.ResultsFile = r
	}
	return o, nil
}

// ParseKnownDifferences reads known-differences.yaml: "[]" or a list of
// entries with exactly the keys case, id, reason and feature, all required.
func ParseKnownDifferences(text string) ([]KnownDifference, error) {
	var out []KnownDifference
	var cur map[string]string
	var curLine int
	done := func() error {
		if cur == nil {
			return nil
		}
		for _, k := range []string{"case", "id", "reason", "feature"} {
			if cur[k] == "" {
				return fmt.Errorf("line %d: entry has no %q", curLine, k)
			}
		}
		out = append(out, KnownDifference{cur["case"], cur["id"], cur["reason"], cur["feature"]})
		cur = nil
		return nil
	}
	sawEmpty := false
	for i, raw := range strings.Split(text, "\n") {
		line := stripComment(strings.TrimRight(raw, "\r"))
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.Contains(raw, "\t") {
			return nil, fmt.Errorf("line %d: tab", i+1)
		}
		if line == "[]" {
			sawEmpty = true
			continue
		}
		body := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(body, "- "); ok && !strings.HasPrefix(raw, " ") {
			if err := done(); err != nil {
				return nil, err
			}
			cur, curLine = map[string]string{}, i+1
			body = strings.TrimSpace(rest)
		} else if cur == nil || !strings.HasPrefix(raw, " ") {
			return nil, fmt.Errorf("line %d: expected \"- case: ...\"", i+1)
		}
		k, v, err := splitKey(body)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		switch k {
		case "case", "id", "reason", "feature":
		default:
			return nil, fmt.Errorf("line %d: unknown key %q", i+1, k)
		}
		if _, dup := cur[k]; dup {
			return nil, fmt.Errorf("line %d: duplicate key %q", i+1, k)
		}
		if cur[k], err = parseScalar(v); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
	}
	if err := done(); err != nil {
		return nil, err
	}
	if sawEmpty && len(out) > 0 {
		return nil, errors.New("\"[]\" next to entries")
	}
	ids := map[string]bool{}
	cases := map[string]bool{}
	for _, k := range out {
		if ids[k.ID] {
			return nil, fmt.Errorf("duplicate known difference id %q", k.ID)
		}
		if cases[k.Case] {
			return nil, fmt.Errorf("case %q listed twice", k.Case)
		}
		ids[k.ID], cases[k.Case] = true, true
	}
	return out, nil
}

// Run replays every case under opts.Root through the engine. It returns an
// error only for a problem that stops the replay (unreadable pin); a bad case
// is a "fail" result.
func Run(opts Options, engine Engine) (*Report, error) {
	rep := &Report{Engine: fmt.Sprintf("%T", engine), Cases: []CaseResult{}}

	var files []string
	err := filepath.WalkDir(opts.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == opts.Root {
				return fs.SkipAll
			}
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".txtar") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var known []KnownDifference
	if data, err := os.ReadFile(opts.KnownDifferencesFile); err == nil {
		if known, err = ParseKnownDifferences(string(data)); err != nil {
			rep.Problems = append(rep.Problems, "known-differences.yaml: "+err.Error())
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	knownBy := map[string]KnownDifference{}
	for _, k := range known {
		knownBy[k.Case] = k
	}

	if len(files) > 0 {
		pinData, err := os.ReadFile(opts.PinFile)
		if err != nil {
			return nil, err
		}
		if rep.Pin, err = ParsePin(string(pinData)); err != nil {
			return nil, err
		}
	}
	loaded := map[string]bool{}
	for _, f := range files {
		rel := strings.TrimLeft(strings.ReplaceAll(strings.TrimPrefix(f, opts.Root), `\`, "/"), "/")
		loaded[rel] = true
		c, err := LoadCase(opts.Root, f, rep.Pin)
		if err != nil {
			rep.Cases = append(rep.Cases, CaseResult{Case: rel, Features: []string{}, Status: StatusFail, Detail: "invalid case: " + err.Error()})
			continue
		}
		if opts.Ruby != "" {
			c = c.ForRuby(opts.Ruby)
		}
		rep.Cases = append(rep.Cases, replay(c, engine, knownBy[c.Path]))
	}
	sort.Slice(rep.Cases, func(i, j int) bool { return rep.Cases[i].Case < rep.Cases[j].Case })

	for _, k := range known {
		if !loaded[path.Clean(k.Case)] {
			rep.Problems = append(rep.Problems, fmt.Sprintf("known difference %q names case %q, which does not exist", k.ID, k.Case))
		}
	}
	return rep, nil
}

// replay decides the status of one case. A case passes only when every
// recorded field was compared and matched; a mismatch on any compared field
// fails it, whatever the other fields; otherwise it is not implemented. A
// known-differences entry must name a case that is compared and mismatches:
// on any other (passing, not implemented, unrecorded) the entry fails the case.
func replay(c *Case, engine Engine, kd KnownDifference) CaseResult {
	r := CaseResult{Case: c.Path, Area: c.Area, Features: c.Features, DryRun: c.Mode == ModeDryRun}
	if kd.ID != "" {
		r.KnownDifference = kd.ID
		listed := false
		for _, f := range c.Features {
			listed = listed || f == kd.Feature
		}
		if !listed {
			r.Status, r.Detail = StatusFail, fmt.Sprintf("known difference %q names feature %q, which the case does not declare", kd.ID, kd.Feature)
			return r
		}
	}
	staleKD := func(why string) CaseResult {
		r.Status = StatusFail
		r.Detail = fmt.Sprintf("listed as known difference %q but %s: there is no difference to tolerate, remove the entry", kd.ID, why)
		return r
	}
	if c.Expected == nil {
		if kd.ID != "" {
			return staleKD("the case has no recording")
		}
		r.Status = StatusUnrecorded
		return r
	}
	v := c.Expected.Valid
	r.Valid = &v
	obs := engine.Run(c)
	if i := slices.IndexFunc(obs.Blocked, func(f string) bool { return isFeatureID(f) && !slices.Contains(c.Features, f) }); i >= 0 {
		r.Status, r.Detail = StatusFail, fmt.Sprintf("the engine reports feature %q as not checked, which the case does not declare in features:", obs.Blocked[i])
		return r
	}
	if obs.Unsupported {
		if kd.ID != "" {
			return staleKD("the engine does not support it")
		}
		r.Status, r.BlockedBy = StatusNotImplemented, obs.Blocked
		return r
	}
	out := Compare(c.Expected, obs)
	missing := c.Expected.Recorded &^ out.Compared
	switch {
	case len(out.Mismatches) > 0 && kd.ID != "":
		r.Status, r.Detail = StatusKnownDifference, strings.Join(out.Mismatches, "; ")
	case len(out.Mismatches) > 0:
		r.Status, r.Detail = StatusFail, strings.Join(out.Mismatches, "\n")
	case out.Compared == 0 && kd.ID != "":
		return staleKD("the engine implements none of its fields")
	case out.Compared == 0:
		r.Status, r.BlockedBy = StatusNotImplemented, obs.Blocked
	case missing != 0 && kd.ID != "":
		return staleKD("its compared fields match and " + strings.Join(missing.Names(), ", ") + " is not compared yet")
	case missing != 0:
		r.Status, r.NotCompared, r.BlockedBy = StatusNotImplemented, missing.Names(), obs.Blocked
	case kd.ID != "":
		return staleKD("it passes")
	default:
		r.Status = StatusPass
	}
	return r
}

// Summary counts the cases per status, then the not-implemented ones per
// reason (each case under every reason it names; "unknown" when it names
// none), most frequent first.
func (r *Report) Summary() string {
	statuses, reasons := map[Status]int{}, map[string]int{}
	for _, c := range r.Cases {
		statuses[c.Status]++
		if c.Status != StatusNotImplemented {
			continue
		}
		if len(c.BlockedBy) == 0 {
			reasons["unknown"]++
		}
		for _, b := range c.BlockedBy {
			reasons[b]++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d cases:", len(r.Cases))
	for _, s := range []Status{StatusPass, StatusFail, StatusKnownDifference, StatusNotImplemented, StatusUnrecorded} {
		fmt.Fprintf(&b, " %s %d", s, statuses[s])
	}
	names := make([]string, 0, len(reasons))
	for k := range reasons {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if reasons[names[i]] != reasons[names[j]] {
			return reasons[names[i]] > reasons[names[j]]
		}
		return names[i] < names[j]
	})
	b.WriteString("\nnot implemented, by reason:")
	for _, n := range names {
		fmt.Fprintf(&b, " %s %d", n, reasons[n])
	}
	return b.String()
}

// WriteResults writes the report as JSON to path, creating its directory.
func (r *Report) WriteResults(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o644)
}

// RunAll replays every case under testdata/compat through the engine, one
// subtest per case, and writes the per-case results to $COMPAT_RESULTS when
// set. Cases without a recording for the pin are "unrecorded" and fail only
// with COMPAT_REQUIRE_RECORDED=1.
func RunAll(t *testing.T, engine Engine) {
	t.Helper()
	opts, err := DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	RunAllWith(t, engine, opts)
}

// RunAllWith is RunAll with explicit options.
func RunAllWith(t *testing.T, engine Engine, opts Options) {
	t.Helper()
	rep, err := Run(opts, engine)
	if err != nil {
		t.Fatal(err)
	}
	if opts.ResultsFile != "" {
		if err := rep.WriteResults(opts.ResultsFile); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range rep.Problems {
		t.Error(p)
	}
	t.Log(rep.Summary())
	report(t, rep, opts)
	// Every other Ruby of the pin (ADR-0011): the same cases, each against its
	// recording for that Ruby; the results file stays the default Ruby's.
	for _, ruby := range rep.Pin.Rubies[min(1, len(rep.Pin.Rubies)):] {
		o := opts
		o.Ruby, o.ResultsFile = ruby, ""
		r, err := Run(o, engine)
		if err != nil {
			t.Fatal(err)
		}
		t.Run("ruby-"+ruby, func(t *testing.T) { report(t, r, o) })
	}
}

// report turns each case result into a subtest.
func report(t *testing.T, rep *Report, opts Options) {
	t.Helper()
	for _, c := range rep.Cases {
		t.Run(strings.TrimSuffix(c.Case, ".txtar"), func(t *testing.T) {
			switch c.Status {
			case StatusFail:
				t.Error(c.Detail)
			case StatusUnrecorded:
				if opts.RequireRecorded {
					t.Error("no recording for the pinned GitLab version (COMPAT_REQUIRE_RECORDED=1)")
				} else {
					t.Skip("unrecorded")
				}
			case StatusNotImplemented:
				t.Skip("not implemented: blocked by " + strings.Join(c.BlockedBy, ", "))
			}
		})
	}
}

// isFeatureID tells a feature id from the other reasons of Observed.Blocked:
// a diagnostic code (SRC001) or a reason of the runner's own (case.*, render.*).
func isFeatureID(f string) bool {
	return f != strings.ToUpper(f) && !strings.HasPrefix(f, "case.") && !strings.HasPrefix(f, "render.")
}
