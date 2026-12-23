// Command compatgen regenerates the compatibility matrix and the list of
// recorded pipelines that are not compared in
// docs/reference/gitlab-compatibility.md from the per-case results written by
// the replay test (internal/compat, COMPAT_RESULTS) and the feature catalogue
// (features.txt). The status of a feature is computed, never written by hand
// (docs/explanation/testing.md §2.4).
//
//	go run ./tools/compatgen            rewrite the generated sections
//	go run ./tools/compatgen -check     fail if rewriting would change the file
//
// Standard library only. Run from the repository root (mise run compat-matrix).
package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
)

//go:embed features.txt
var catalogueText string

const (
	beginMarker = "<!-- BEGIN GENERATED: compat-matrix (tools/compatgen) -->"
	endMarker   = "<!-- END GENERATED: compat-matrix -->"

	pipelinesBegin = "<!-- BEGIN GENERATED: pipelines-not-compared (tools/compatgen) -->"
	pipelinesEnd   = "<!-- END GENERATED: pipelines-not-compared -->"
)

// capped, when set, says why the feature is never better than Partial.
type feature struct{ id, title, planned, capped string }

type group struct {
	heading  string
	features []feature
}

// parseCatalogue reads features.txt: "## heading" opens a group, other lines
// are "id | title | planned", with an optional
// "| never complete: why".
func parseCatalogue(text string) ([]group, error) {
	var groups []group
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "## "):
		case strings.HasPrefix(line, "## "):
			groups = append(groups, group{heading: strings.TrimPrefix(line, "## ")})
		default:
			if len(groups) == 0 {
				return nil, fmt.Errorf("features.txt:%d: feature before the first ## heading", n)
			}
			parts := strings.Split(line, " | ")
			capped, ok := "", true
			if len(parts) == 4 {
				capped, ok = strings.CutPrefix(strings.TrimSpace(parts[3]), "never complete: ")
				parts = parts[:3]
			}
			if !ok || len(parts) != 3 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
				return nil, fmt.Errorf("features.txt:%d: want \"id | title | planned\", got %q", n, line)
			}
			f := feature{strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2]), capped}
			if seen[f.id] {
				return nil, fmt.Errorf("features.txt:%d: duplicate feature id %q", n, f.id)
			}
			seen[f.id] = true
			g := &groups[len(groups)-1]
			g.features = append(g.features, f)
		}
	}
	return groups, nil
}

// caseResult mirrors the fields of internal/compat.CaseResult that matter here.
type caseResult struct {
	Case            string   `json:"case"`
	Area            string   `json:"area"`
	Detail          string   `json:"detail"`
	Features        []string `json:"features"`
	Valid           *bool    `json:"valid"`
	Status          string   `json:"status"`
	KnownDifference string   `json:"known_difference"`
	NotCompared     []string `json:"not_compared"`
	BlockedBy       []string `json:"blocked_by"`
	DryRun          bool     `json:"dry_run"`
}

type results struct {
	Pin      json.RawMessage `json:"pin"`
	Engine   string          `json:"engine"`
	Problems []string        `json:"problems"`
	Cases    []caseResult    `json:"cases"`
}

func readResults(file string) ([]caseResult, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("%w (run the replay test with COMPAT_RESULTS set; mise run compat-matrix does)", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var r results
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return r.Cases, nil
}

// status computes the matrix status of one feature from the cases naming it.
func status(cases []caseResult) string {
	total, pass := len(cases), 0
	var kds []string
	hasValid, hasInvalid := false, false
	waiting, pending := 0, map[string]bool{}
	for _, c := range cases {
		switch c.Status {
		case "not-implemented":
			if len(c.NotCompared) > 0 {
				waiting++
				for _, f := range c.NotCompared {
					pending[f] = true
				}
			}
		case "pass":
			pass++
			if c.Valid != nil {
				if *c.Valid {
					hasValid = true
				} else {
					hasInvalid = true
				}
			}
		case "known-difference":
			kds = append(kds, c.KnownDifference)
		}
	}
	sort.Strings(kds)
	// A not-implemented case whose compared fields all match is progress the
	// status cannot show: say how many, and which fields they still wait for.
	var waitNote string
	if waiting > 0 {
		names := make([]string, 0, len(pending))
		for f := range pending {
			names = append(names, f)
		}
		sort.Strings(names)
		waitNote = fmt.Sprintf("%d of %d cases match so far, %s not compared", waiting, total, strings.Join(names, ", "))
	}
	switch {
	case pass == 0 && len(kds) == 0 && waitNote == "":
		return "Not implemented"
	case pass == 0 && len(kds) == 0 && waiting == total:
		return "Composition matches, validation pending (" + waitNote + ")"
	case pass == 0 && len(kds) == 0:
		return "Not implemented (" + waitNote + ")"
	case pass == total && hasValid && hasInvalid:
		return "Implemented"
	}
	var notes []string
	notes = append(notes, fmt.Sprintf("%d of %d cases pass", pass, total))
	if len(kds) > 0 {
		notes = append(notes, "known differences: "+strings.Join(kds, ", "))
	}
	if pass == total && (!hasValid || !hasInvalid) {
		notes = append(notes, "needs a valid and an invalid case")
	}
	if waitNote != "" {
		notes = append(notes, waitNote)
	}
	return "Partial (" + strings.Join(notes, "; ") + ")"
}

// capStatus keeps a feature that no recording can show whole at Partial.
func capStatus(s, why string) string {
	switch {
	case why == "":
		return s
	case s == "Implemented":
		return "Partial (every case passes; " + why + ")"
	case strings.HasPrefix(s, "Partial ("):
		return strings.TrimSuffix(s, ")") + "; " + why + ")"
	}
	return "Partial (" + why + ")"
}

// render produces the text between the markers.
func render(groups []group, cases []caseResult) (string, error) {
	known := map[string]bool{}
	for _, g := range groups {
		for _, f := range g.features {
			known[f.id] = true
		}
	}
	byFeature := map[string][]caseResult{}
	var unknown []string
	for _, c := range cases {
		for _, id := range c.Features {
			if !known[id] {
				unknown = append(unknown, fmt.Sprintf("%s names feature %q", c.Case, id))
				continue
			}
			byFeature[id] = append(byFeature[id], c)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return "", fmt.Errorf("features missing from tools/compatgen/features.txt:\n  %s", strings.Join(unknown, "\n  "))
	}
	var parts []string
	for _, g := range groups {
		var b strings.Builder
		fmt.Fprintf(&b, "### %s\n\n| Feature id | Feature | Status | Planned |\n|---|---|---|---|\n", g.heading)
		for _, f := range g.features {
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", f.id, f.title, capStatus(status(byFeature[f.id]), f.capped), f.planned)
		}
		parts = append(parts, b.String())
	}
	return "\n" + strings.Join(parts, "\n") + "\n", nil
}

// reasons words the blocked_by of a pipeline in plain words, and says whether
// all of them are facts the context leaves out: then giving the facts is enough.
func reasons(blockedBy []string) (words string, contextOnly bool) {
	var facts, other []string
	contextOnly = len(blockedBy) > 0
	for _, why := range blockedBy {
		if name, ok := strings.CutPrefix(why, "case.context."); ok {
			facts = append(facts, "`"+name+"`")
			continue
		}
		switch why {
		case "RUL007": // the include stage names the fact in its message only
			other = append(other, "an include or a rule reads a fact the context does not give (`RUL007`)")
			continue
		case "rules.regexp":
			other = append(other, "a regular expression, or a path it is matched against, that the tool does not evaluate (`rules.regexp`)")
		default:
			other = append(other, "the tool does not check `"+why+"`")
		}
		contextOnly = false
	}
	sort.Strings(facts)
	const give = "the context does not give "
	switch n := len(facts); {
	case n == 1:
		other = append(other, give+facts[0])
	case n == 2:
		other = append(other, give+facts[0]+" and "+facts[1])
	case n > 2:
		other = append(other, fmt.Sprintf("%s%d facts (%s, %s and %d more)", give, n, facts[0], facts[1], n-2))
	}
	if len(other) == 0 {
		return "no reason given", false
	}
	return strings.Join(other, "; "), contextOnly
}

// renderPipelines lists the recorded pipelines (dry_run cases) that are not
// compared, the ones internal/compat's TestPipelineParity logs.
func renderPipelines(cases []caseResult) string {
	total := 0
	var rows []string
	for _, c := range cases {
		if !c.DryRun || c.Status == "unrecorded" {
			continue
		}
		total++
		if c.Status != "not-implemented" {
			continue
		}
		words, contextOnly := reasons(c.BlockedBy)
		kind := "the tool does not reproduce this yet"
		if contextOnly {
			kind = "the context leaves the fact out"
		}
		rows = append(rows, fmt.Sprintf("| `%s` | %s | %s |\n", c.Case, kind, words))
	}
	sort.Strings(rows)
	return fmt.Sprintf("\n%d of %d recorded pipelines are not compared.\n\n| Case | Kind | Reason |\n|---|---|---|\n%s\n", len(rows), total, strings.Join(rows, ""))
}

// splice replaces what lies between the markers.
func splice(doc, begin, end, body string) (string, error) {
	b := strings.Index(doc, begin)
	e := strings.Index(doc, end)
	if b < 0 || e < 0 || e < b {
		return "", fmt.Errorf("the page needs the lines %q and %q, in this order", begin, end)
	}
	return doc[:b+len(begin)] + "\n" + body + doc[e:], nil
}

func run(resultsFile, docFile string, check bool) error {
	groups, err := parseCatalogue(catalogueText)
	if err != nil {
		return err
	}
	cases, err := readResults(resultsFile)
	if err != nil {
		return err
	}
	body, err := render(groups, cases)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(docFile)
	if err != nil {
		return err
	}
	updated, err := splice(string(old), beginMarker, endMarker, body)
	if err == nil {
		updated, err = splice(updated, pipelinesBegin, pipelinesEnd, renderPipelines(cases))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", docFile, err)
	}
	if updated == string(old) {
		return nil
	}
	if check {
		return fmt.Errorf("%s is out of date: run `mise run compat-matrix` and commit the result", docFile)
	}
	return os.WriteFile(docFile, []byte(updated), 0o644)
}

func main() {
	resultsFile := flag.String("results", "dist/compat-results.json", "per-case results written by the replay test")
	docFile := flag.String("doc", "docs/reference/gitlab-compatibility.md", "the page to rewrite")
	check := flag.Bool("check", false, "fail instead of rewriting when the page is out of date")
	flag.Parse()
	if err := run(*resultsFile, *docFile, *check); err != nil {
		fmt.Fprintln(os.Stderr, "compatgen:", err)
		if errors.Is(err, os.ErrNotExist) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}
