package explain

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// DiffSide is one of the two configurations Diff compares.
type DiffSide struct {
	// Composed is the entry stage's output ({stages, variables, workflow,
	// jobs}: engine.Result.Composed); nil when that stage did not compose.
	Composed *tree.Node
	// Merged is GitLab's merged configuration (engine.Result.Merged): the
	// hidden jobs and the global keys Composed does not hold come from it.
	Merged *tree.Node
	// Graph names the side's documents; it may be nil.
	Graph *Graph
}

// Diff is the semantic difference of two configurations, A and B
// (openspec semantic-diff spec): the global section, then each job that is
// added, removed or changed.
type Diff struct {
	// Changed reports whether the two sides differ.
	Changed bool `json:"changed"`
	// Global are the changes of the top-level keys that are not jobs.
	Global []Change `json:"global"`
	// Jobs are the jobs that differ: in B's order, then the removed ones in
	// A's order.
	Jobs []JobDiff `json:"jobs"`
}

// JobDiff is one job (hidden jobs included) that differs between the sides.
type JobDiff struct {
	Name string `json:"name"`
	// Status is "added", "removed" or "changed".
	Status string `json:"status"`
	// A and B are where the job is defined on each side; nil on the side
	// that lacks it.
	A *JobSite `json:"a"`
	B *JobSite `json:"b"`
	// Changes are the job's changed key paths, in the job's key order; empty
	// for an added or removed job.
	Changes []Change `json:"changes"`
}

// JobSite is where a job's key is written.
type JobSite struct {
	Pos      *Position   `json:"pos"`
	Includes []ChainLink `json:"includes"`
}

// Change is one key path whose value differs.
type Change struct {
	// Path is relative to the job, or to the root for the global section.
	Path prov.Path `json:"path"`
	// Status is "added", "removed" or "changed".
	Status string `json:"status"`
	// A and B are the value on each side with its history; nil on the side
	// that lacks it.
	A *Value `json:"a"`
	B *Value `json:"b"`
}

// Value is one side of a change: the value in Ruby's inspect form and where
// it comes from, as Explain names it.
type Value struct {
	Kind      string      `json:"kind"`
	Value     string      `json:"value"`
	Enclosing []Enclosing `json:"enclosing"`
	Derived
}

// rootKeys is Root::ALLOWED_KEYS (internal/entry/keyword/root.go): the
// top-level keys of the merged configuration that are not jobs.
var rootKeys = map[string]bool{"default": true, "include": true, "before_script": true, "image": true, "services": true,
	"after_script": true, "variables": true, "stages": true, "cache": true, "workflow": true}

// section is an ordered name -> value list of one side.
type section struct {
	names  []string
	values map[string]*tree.Node
	keys   map[string]*tree.Node
}

func (s *section) add(k, v *tree.Node) {
	name := tree.KeyString(k)
	if _, dup := s.values[name]; dup {
		return
	}
	s.names = append(s.names, name)
	s.values[name] = v
	s.keys[name] = k
}

func newSection() *section {
	return &section{values: map[string]*tree.Node{}, keys: map[string]*tree.Node{}}
}

// split returns the global section and the jobs of a side: the composed
// stages, variables and workflow and the merged global keys Composed lacks
// (default, include, …); every other merged key is a job, valued as composed
// when the entry stage composed it (default: and inherit: applied), else as
// merged (hidden jobs).
func (s DiffSide) split() (global, jobs *section) {
	global, jobs = newSection(), newSection()
	composed, composedJobs := newSection(), newSection()
	if c := s.Composed; c != nil && c.Kind() == tree.KindMap {
		composed = entries(c)
		if j := composed.values["jobs"]; j != nil && j.Kind() == tree.KindMap {
			composedJobs = entries(j)
		}
	}
	for _, name := range composed.names {
		if v := composed.values[name]; name != "jobs" && v != nil && v.Kind() != tree.KindNull {
			global.add(composed.keys[name], v)
		}
	}
	if m := s.Merged; m != nil && m.Kind() == tree.KindMap {
		for k, v := range m.Map().All() {
			name := tree.KeyString(k)
			if rootKeys[name] {
				if _, ok := composed.values[name]; !ok {
					global.add(k, v)
				}
				continue
			}
			if cv, ok := composedJobs.values[name]; ok {
				v = cv
			}
			jobs.add(k, v)
		}
	}
	return global, jobs
}

// Compare compares a and b: the global section key by key, and the jobs by
// name. Equal values (tree.Equal, whatever their provenance or key order)
// are not reported.
func Compare(a, b DiffSide) *Diff {
	ga, ja := a.split()
	gb, jb := b.split()
	d := &Diff{Jobs: []JobDiff{}}
	d.Global = (&cmp{ga: a.Graph, gb: b.Graph}).sections(prov.Path{}, ga, gb)
	for _, name := range jb.names {
		vb := jb.values[name]
		va, ok := ja.values[name]
		switch {
		case !ok:
			d.Jobs = append(d.Jobs, JobDiff{Name: name, Status: "added", B: site(b.Graph, jb.keys[name]), Changes: []Change{}})
		case !tree.Equal(va, vb):
			c := &cmp{ga: a.Graph, gb: b.Graph, ra: va, rb: vb}
			d.Jobs = append(d.Jobs, JobDiff{Name: name, Status: "changed", A: site(a.Graph, ja.keys[name]), B: site(b.Graph, jb.keys[name]),
				Changes: c.values(prov.Path{}, va, vb)})
		}
	}
	for _, name := range ja.names {
		if _, ok := jb.values[name]; !ok {
			d.Jobs = append(d.Jobs, JobDiff{Name: name, Status: "removed", A: site(a.Graph, ja.keys[name]), Changes: []Change{}})
		}
	}
	d.Changed = len(d.Global) > 0 || len(d.Jobs) > 0
	return d
}

// cmp compares values under the roots ra and rb (a job of each side, or nil
// for the global section), named by ga and gb.
type cmp struct {
	ga, gb *Graph
	ra, rb *tree.Node
}

// sections compares two key lists at p: B's keys in order, then the keys
// only A has, in A's order.
func (c *cmp) sections(p prov.Path, a, b *section) []Change {
	out := []Change{}
	for _, name := range b.names {
		vb := b.values[name]
		if va, ok := a.values[name]; ok {
			out = append(out, c.values(p.Key(name), va, vb)...)
		} else {
			out = append(out, Change{Path: p.Key(name), Status: "added", B: value(c.gb, c.rb, p.Key(name), vb)})
		}
	}
	for _, name := range a.names {
		if _, ok := b.values[name]; !ok {
			out = append(out, Change{Path: p.Key(name), Status: "removed", A: value(c.ga, c.ra, p.Key(name), a.values[name])})
		}
	}
	return out
}

// values compares two values at p: two maps key by key, anything else as a
// whole (a sequence that differs is one change).
func (c *cmp) values(p prov.Path, va, vb *tree.Node) []Change {
	if tree.Equal(va, vb) {
		return []Change{}
	}
	if va.Kind() == tree.KindMap && vb.Kind() == tree.KindMap {
		return c.sections(p, entries(va), entries(vb))
	}
	return []Change{{Path: p, Status: "changed", A: value(c.ga, c.ra, p, va), B: value(c.gb, c.rb, p, vb)}}
}

// entries is the key list of map m.
func entries(m *tree.Node) *section {
	s := newSection()
	for k, v := range m.Map().All() {
		s.add(k, v)
	}
	return s
}

// value describes n, found at p under root (nil: no enclosing steps).
func value(g *Graph, root *tree.Node, p prov.Path, n *tree.Node) *Value {
	e := OfNode(root, g, p, n)
	enc := []Enclosing{}
	for _, x := range e.Enclosing {
		if !x.Of.IsRoot() { // the job's own normalize encloses every key
			enc = append(enc, x)
		}
	}
	return &Value{Kind: e.Kind, Value: e.Value, Enclosing: enc, Derived: e.Derived}
}

// site is where a job's key is written, nil when the key has no position.
func site(g *Graph, key *tree.Node) *JobSite {
	s := &JobSite{Includes: []ChainLink{}}
	if key != nil {
		if s.Pos = g.position(key.Span()); s.Pos != nil {
			s.Includes = g.IncludeChain(s.Pos.Doc)
		}
	}
	return s
}

// JSON returns the diff as indented JSON with a trailing newline.
func (d *Diff) JSON() ([]byte, error) { return marshal(d) }

// Text renders the diff for people, the sides named a and b:
//
//	global
//	  ~ stages
//	    a: [".pre", "build", ".post"]
//	      written at  a.yml:1:9
//	    b: …
//	job build changed (a.yml:3:1, b.yml:3:1)
//	  ~ image.name
//	    a: "alpine"
//	      written at  a.yml:4:10
//	    b: "golang"
//	      written at  b.yml:4:10
//	job lint added (b.yml:7:1)
//	job old removed (a.yml:9:1)
//
// "+" marks a key only b has, "-" one only a has, "~" a changed value.
func (d *Diff) Text() string {
	var sb strings.Builder
	if len(d.Global) > 0 {
		sb.WriteString("global\n")
		writeChanges(&sb, d.Global)
	}
	for _, j := range d.Jobs {
		sb.WriteString("job " + j.Name + " " + j.Status)
		var at []string
		for _, s := range []*JobSite{j.A, j.B} {
			if s != nil && s.Pos != nil {
				at = append(at, s.Pos.String())
			}
		}
		if len(at) > 0 {
			sb.WriteString(" (" + strings.Join(at, ", ") + ")")
		}
		sb.WriteString("\n")
		for _, s := range []*JobSite{j.A, j.B} {
			if s != nil && len(s.Includes) > 1 && (j.Status != "changed" || s == j.B) {
				sb.WriteString("  include     " + chainText(s.Includes) + "\n")
				break
			}
		}
		writeChanges(&sb, j.Changes)
	}
	return sb.String()
}

func writeChanges(sb *strings.Builder, cs []Change) {
	mark := map[string]string{"added": "+", "removed": "-", "changed": "~"}
	for _, c := range cs {
		sb.WriteString("  " + mark[c.Status] + " " + c.Path.Dotted() + "\n")
		for _, side := range []struct {
			name string
			v    *Value
		}{{"a", c.A}, {"b", c.B}} {
			if side.v == nil {
				continue
			}
			sb.WriteString("    " + side.name + ": " + side.v.Value + "\n")
			writeEnclosing(sb, side.v.Enclosing, "      ")
			writeDerived(sb, side.v.Derived, "      ")
		}
	}
}
