package invariants

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// Entry is the file name of the entry document Generate writes.
const Entry = ".gitlab-ci.yml"

// Generate returns a small multi-file configuration drawn from seed, as file
// name → content, with Entry as the entry document. The same seed gives the
// same files. The configurations exercise what the slice composes: local
// includes (list and string forms, nested, sometimes missing or repeated),
// extends chains across files (sometimes unknown or circular), !reference,
// anchors and aliases, merge keys, duplicate keys, typed and quoted keys,
// implicit typing (on, 010, 1_000, ~, dates), block scalars and stages.
// Most are valid; some are not, on purpose.
func Generate(seed uint64) map[string]string {
	g := &gen{r: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), definedIn: map[string][]string{}}
	n := g.r.IntN(4) // included files
	files := map[string]string{}
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("inc%d.yml", i)
		if i == 0 {
			names[i] = "inc.yml"
		}
	}
	for i := n - 1; i >= 0; i-- {
		files[names[i]] = g.file(names[i+1:])
		g.definedIn[names[i]] = g.defined
	}
	files[Entry] = g.file(names)
	return files
}

type gen struct {
	r *rand.Rand
	b strings.Builder
	// anchors defined so far in the current file, by kind.
	maps, seqs, scalars []string
	nAnchor             int
	// defined are the templates of the current file and of the files it
	// includes; definedIn keeps them per file written.
	defined   []string
	definedIn map[string][]string
}

func (g *gen) pick(xs ...string) string { return xs[g.r.IntN(len(xs))] }
func (g *gen) chance(p float64) bool    { return g.r.Float64() < p }

func (g *gen) line(indent int, format string, args ...any) {
	g.b.WriteString(strings.Repeat("  ", indent))
	fmt.Fprintf(&g.b, format, args...)
	g.b.WriteByte('\n')
}

func (g *gen) anchor(kind *[]string) string {
	name := g.newAnchor()
	*kind = append(*kind, name)
	return name
}

// newAnchor returns a fresh anchor name, not yet usable by aliases.
func (g *gen) newAnchor() string {
	g.nAnchor++
	return fmt.Sprintf("a%d", g.nAnchor)
}

// file writes one document that may include the files in later.
func (g *gen) file(later []string) string {
	g.b.Reset()
	g.maps, g.seqs, g.scalars, g.defined = nil, nil, nil, nil
	if len(later) > 0 && g.chance(0.85) {
		for _, f := range g.includes(later) {
			g.defined = append(g.defined, g.definedIn[f]...)
		}
	}
	if g.chance(0.3) {
		g.line(0, "stages: [%s]", g.pick("build, test", "build, build", "test", "build, test, deploy"))
	}
	for i, n := 0, 1+g.r.IntN(4); i < n; i++ {
		switch g.r.IntN(5) {
		case 0, 1:
			g.template()
		default:
			g.job()
		}
	}
	if g.chance(0.2) {
		g.line(0, "variables:")
		g.variables(1)
	}
	return g.b.String()
}

// includes writes an include: of some of later and returns those.
func (g *gen) includes(later []string) []string {
	var picked []string
	for _, f := range later {
		if g.chance(0.6) {
			picked = append(picked, f)
		}
	}
	switch {
	case g.chance(0.05):
		picked = append(picked, "missing.yml")
	case len(picked) > 0 && g.chance(0.1):
		picked = append(picked, picked[0]) // repeated
	}
	switch {
	case len(picked) == 0:
		return nil
	case len(picked) == 1 && g.chance(0.5):
		g.line(0, "include: %s", picked[0])
	default:
		g.line(0, "include:")
		for _, f := range picked {
			if g.chance(0.3) {
				g.line(1, "- local: %s", f)
			} else {
				g.line(1, "- %s", f)
			}
		}
	}
	return picked
}

var (
	templates = []string{".t0", ".t1", ".t2", ".t3"}
	jobs      = []string{"job0", "job1", "job2", "build", "test"}
)

func (g *gen) template() {
	name := g.pick(templates...)
	anchor := ""
	if g.chance(0.4) {
		anchor = g.newAnchor()
		g.line(0, "%s: &%s", name, anchor)
	} else {
		g.line(0, "%s:", name)
	}
	if g.chance(0.4) {
		g.extends(name)
	}
	if g.chance(0.7) {
		g.line(1, "script: [%s]", g.pick("make", "'make test'", "echo"))
	}
	g.body(1)
	if anchor != "" { // usable once the mapping is complete
		g.maps = append(g.maps, anchor)
	}
	g.defined = append(g.defined, name)
}

func (g *gen) job() {
	name := g.pick(jobs...)
	g.line(0, "%s:", name)
	if g.chance(0.6) {
		g.extends(name)
	}
	if len(g.maps) > 0 && g.chance(0.3) {
		if len(g.maps) > 1 && g.chance(0.4) {
			g.line(1, "<<: [*%s, *%s]", g.pick(g.maps...), g.pick(g.maps...))
		} else {
			g.line(1, "<<: *%s", g.pick(g.maps...))
		}
	}
	g.body(1)
}

// extends mostly names templates already written (in this file or an
// included one); sometimes an unknown one, or one written later.
func (g *gen) extends(self string) {
	pool := g.defined
	if len(pool) == 0 && !g.chance(0.1) {
		return
	}
	if len(pool) == 0 || g.chance(0.05) {
		pool = append(append([]string(nil), templates...), ".missing")
	}
	base := g.pick(pool...)
	if base == self && !g.chance(0.2) {
		return
	}
	if g.chance(0.3) {
		g.line(1, "extends: [%s, %s]", base, g.pick(pool...))
	} else {
		g.line(1, "extends: %s", base)
	}
}

// body writes a job's keys, sometimes one twice.
func (g *gen) body(ind int) {
	keys := []string{"image", "script", "tags", "variables", "before_script", "retry", "when", "cache"}
	n := 1 + g.r.IntN(4)
	for i := 0; i < n; i++ {
		k := g.pick(keys...)
		g.key(ind, k)
		if g.chance(0.08) {
			g.key(ind, k) // duplicate key
		}
	}
}

func (g *gen) key(ind int, k string) {
	switch k {
	case "image":
		g.line(ind, "image: %s", g.scalar("alpine", "'golang:1.25'", `"ruby:3.4"`, "node:22 # comment"))
	case "script", "before_script":
		g.script(ind, k)
	case "tags":
		switch {
		case len(g.seqs) > 0 && g.chance(0.3):
			g.line(ind, "tags: *%s", g.pick(g.seqs...))
		case g.chance(0.3):
			g.line(ind, "tags: &%s [docker, %s]", g.anchor(&g.seqs), g.pick("linux", "on", "'yes'"))
		default:
			g.line(ind, "tags:")
			g.line(ind+1, "- docker")
			g.line(ind+1, "- %s", g.scalar("linux", "arm64"))
		}
	case "variables":
		if len(g.maps) > 0 && g.chance(0.2) {
			g.line(ind, "variables: *%s", g.pick(g.maps...))
			return
		}
		g.line(ind, "variables:")
		g.variables(ind + 1)
	case "retry":
		g.line(ind, "retry: %s", g.pick("2", "0x1", "1_0", "~"))
	case "when":
		g.line(ind, "when: %s", g.pick("manual", "on_success", "'always'", "never"))
	case "cache":
		g.line(ind, "cache:")
		g.line(ind+1, "key: %s", g.scalar("k1", `"k-2"`))
		g.line(ind+1, "paths: [vendor/, %s]", g.pick("node_modules/", "'a b/'"))
	}
}

// scalar returns one of xs, sometimes anchored, or an alias of an earlier
// scalar anchor.
func (g *gen) scalar(xs ...string) string {
	if len(g.scalars) > 0 && g.chance(0.15) {
		return "*" + g.pick(g.scalars...)
	}
	v := g.pick(xs...)
	if g.chance(0.15) && !strings.Contains(v, "#") {
		return "&" + g.anchor(&g.scalars) + " " + v
	}
	return v
}

func (g *gen) script(ind int, k string) {
	switch g.r.IntN(5) {
	case 0:
		g.line(ind, "%s: [make, \"echo hi\", 'a''b']", k)
	case 1:
		g.line(ind, "%s: !reference [%s, %s]", k, g.target(), g.pick("script", "script", "before_script", "missing"))
	case 2:
		g.line(ind, "%s: |", k)
		g.line(ind+1, "echo one")
		g.line(ind+1, "echo two")
	case 3:
		g.line(ind, "%s:", k)
		g.line(ind+1, "- echo \"%s\"", g.pick("a", "b\\tc"))
		g.line(ind+1, "- !reference [%s, script]", g.target())
	default:
		g.line(ind, "%s: %s", k, g.scalar("make", "'make all'", ">-\n"+strings.Repeat("  ", ind+1)+"folded text"))
	}
}

// target is a template for !reference: mostly one already written.
func (g *gen) target() string {
	if len(g.defined) > 0 && g.chance(0.9) {
		return g.pick(g.defined...)
	}
	return g.pick(templates...)
}

// variables writes a variables mapping with typed, quoted and implicitly
// typed keys and values.
func (g *gen) variables(ind int) {
	keys := []string{"A", "B", "'C'", `"D E"`, "1", "true", "~", "1.5", "on", "'2001-01-01'"}
	vals := []string{"x", "on", "010", "1_000", "0x1F", "~", "1.0", "'1'", "12:30:00", "\"q\\\"q\"", "|\n" + strings.Repeat("  ", ind+1) + "block"}
	if g.chance(0.02) {
		vals = append(vals, "2001-01-01") // a Date: GitLab refuses the class
	}
	if len(g.maps) > 0 && g.chance(0.2) {
		g.line(ind, "<<: *%s", g.pick(g.maps...))
	}
	n := 1 + g.r.IntN(3)
	for i := 0; i < n; i++ {
		k := g.pick(keys...)
		g.line(ind, "%s: %s", k, g.pick(vals...))
		if g.chance(0.1) {
			g.line(ind, "%s: %s", k, g.pick(vals...))
		}
	}
}
