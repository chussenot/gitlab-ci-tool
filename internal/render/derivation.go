package render

import (
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// DocName names a document for output, typically by its path. A nil DocName,
// or one returning "", prints prov.DocID's own form (doc0, doc1, …).
type DocName func(prov.DocID) string

// Derivation renders the derivation DAG of d as an indented text tree, one
// line per step, for explain and trace:
//
//	merged override b.yml:3:8-3:12 {cause include-merge, ...}
//	  loaded parse b.yml:3:8-3:12 {lexeme "x", style plain, ...}
//	  overrides:
//	    loaded parse a.yml:2:8-2:12 {...}
//
// A line is `<stage> <op>[ <document>:<line>:<col>[-<line>:<col>]][ {<detail>}]`.
// The position is omitted for a synthesised step (inject). The inputs follow
// at one more level of indentation (two spaces), in order; the values the step
// shadowed follow under an `overrides:` line. A derivation reachable more than
// once is printed in full the first time, labelled `#n` (n counts shared
// derivations in print order), and later as `-> #n`. The output ends with a
// newline and depends only on d and names.
func Derivation(d *prov.Derivation, names DocName) string {
	if d == nil {
		return "<no derivation>\n"
	}
	// Count how many edges lead to each derivation to label the shared ones.
	refs := map[*prov.Derivation]int{d: 1}
	d.Walk(prov.AllEdges, func(x *prov.Derivation) bool {
		for _, c := range x.Inputs() {
			refs[c]++
		}
		for _, c := range x.Shadowed() {
			refs[c]++
		}
		return true
	})
	r := &derivRenderer{names: names, refs: refs, label: map[*prov.Derivation]int{}}
	r.write(d, 0)
	return r.sb.String()
}

type derivRenderer struct {
	sb    strings.Builder
	names DocName
	refs  map[*prov.Derivation]int
	label map[*prov.Derivation]int
}

func (r *derivRenderer) doc(id prov.DocID) string {
	if r.names != nil {
		if s := r.names(id); s != "" {
			return s
		}
	}
	return id.String()
}

func (r *derivRenderer) span(s prov.Span) string {
	if !s.IsValid() {
		return "-"
	}
	out := fmt.Sprintf("%s:%d:%d", r.doc(s.Start.Doc), s.Start.Line, s.Start.Col)
	if s.Start != s.End {
		out += fmt.Sprintf("-%d:%d", s.End.Line, s.End.Col)
	}
	return out
}

func (r *derivRenderer) write(d *prov.Derivation, depth int) {
	pad := strings.Repeat("  ", depth)
	if n, seen := r.label[d]; seen {
		fmt.Fprintf(&r.sb, "%s-> #%d\n", pad, n)
		return
	}
	line := d.Stage().String() + " " + d.Op().String()
	if sp, ok := d.Pos(); ok {
		line += " " + r.span(sp)
	}
	if det := d.Detail(); det != nil {
		line += " {" + det.String() + "}"
	}
	if r.refs[d] > 1 {
		r.label[d] = len(r.label) + 1
		line = fmt.Sprintf("#%d %s", r.label[d], line)
	}
	r.sb.WriteString(pad + line + "\n")
	for _, c := range d.Inputs() {
		r.write(c, depth+1)
	}
	if len(d.Shadowed()) > 0 {
		r.sb.WriteString(pad + "  overrides:\n")
		for _, c := range d.Shadowed() {
			r.write(c, depth+2)
		}
	}
}
