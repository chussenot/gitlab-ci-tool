package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func runIncludes(inv *invocation) (int, error) {
	fs := newFlagSet("includes")
	c := &config{cmd: "includes"}
	c.register(fs)
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	format, err := c.checkFormat([]string{"tree", "dot", "json"}, map[string]string{"text": "tree"})
	if err != nil {
		return 0, err
	}
	s, err := c.run(inv, pos, prov.StageMerged)
	if err != nil {
		return 0, err
	}
	g := newIncludeView(s)
	code := exitFor(s)
	switch format {
	case "json":
		data, err := json.MarshalIndent(g.json(), "", "  ")
		if err != nil {
			return 0, failf("includes: %v", err)
		}
		envelope(inv, s, "includes", data)
		return code, nil
	case "dot":
		emitDiagnostics(inv, s)
		fmt.Fprint(inv.stdout, g.dot())
	default:
		emitDiagnostics(inv, s)
		fmt.Fprint(inv.stdout, g.tree())
	}
	return code, nil
}

// includeView is the include graph with a name for every document and a reason
// for every include that was not followed.
type includeView struct {
	s       *session
	g       *include.Graph
	reasons []string // per edge: why it was not followed; "" for a loaded edge
}

func newIncludeView(s *session) *includeView {
	v := &includeView{s: s, g: s.res.Graph}
	if v.g == nil {
		return v
	}
	diags := s.res.Diags.All()
	v.reasons = make([]string, len(v.g.Edges))
	for i, e := range v.g.Edges {
		switch {
		case e.Status == include.EdgeLoaded:
		case e.Status == include.EdgeSkipped && e.Rule != "":
			v.reasons[i] = "by " + e.Rule
		case e.Status == include.EdgeSkipped:
			v.reasons[i] = "no rule matched"
		default:
			v.reasons[i] = reasonFor(diags, e)
		}
	}
	return v
}

// reasonFor finds the diagnostic recorded for the include entry of e: the
// first one whose span lies in the entry, in the including document. GitLab's
// own message is preferred for a failed include, the tool's for an
// unsupported one.
func reasonFor(diags []diag.Diagnostic, e include.Edge) string {
	for _, d := range diags {
		if d.Span == nil || d.Span.Start.Doc != e.Parent {
			continue
		}
		if d.Span.Start.Offset < e.Entry.Start.Offset || d.Span.Start.Offset > e.Entry.End.Offset {
			continue
		}
		if e.Status == include.EdgeFailed && d.GitLab != "" {
			return d.GitLab
		}
		return d.Message
	}
	return ""
}

func (v *includeView) name(id prov.DocID) string { return v.s.names(id) }

func (v *includeView) edgeText(e include.Edge) string {
	if e.Index < 0 { // not in the resolved list: its entry's path
		return fmt.Sprintf("%s, line %d", e.Path.Dotted(), e.Entry.Start.Line)
	}
	text := fmt.Sprintf("include[%d], line %d", e.Index, e.Entry.Start.Line)
	if e.Lock != nil && len(e.Lock.Assumptions) > 0 {
		text += ", assumes " + strings.Join(e.Lock.Assumptions, ", ")
	}
	return text
}

func (v *includeView) target(i int) string {
	e := v.g.Edges[i]
	if e.Child != nil {
		return v.name(*e.Child)
	}
	return e.Kind.String() + ": " + e.Location
}

// tree prints the documents depth first, each below the document that
// includes it, edges in processing order within a parent.
func (v *includeView) tree() string {
	if v.g == nil || !v.g.HasRoot {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(v.name(v.g.Root) + "\n")
	var walk func(parent prov.DocID, depth int, seen map[prov.DocID]bool)
	walk = func(parent prov.DocID, depth int, seen map[prov.DocID]bool) {
		for i, e := range v.g.Edges {
			if e.Parent != parent {
				continue
			}
			sb.WriteString(strings.Repeat("  ", depth) + "→ " + v.target(i) + " (" + v.edgeText(e) + ")")
			switch e.Status {
			case include.EdgeFailed:
				sb.WriteString(" failed")
			case include.EdgeUnsupported:
				sb.WriteString(" not followed")
			case include.EdgeSkipped:
				sb.WriteString(" skipped")
			}
			if r := v.reasons[i]; r != "" {
				sb.WriteString(": " + r)
			}
			sb.WriteString("\n")
			if e.Child != nil && !seen[*e.Child] {
				seen[*e.Child] = true
				walk(*e.Child, depth+1, seen)
			}
		}
	}
	walk(v.g.Root, 1, map[prov.DocID]bool{v.g.Root: true})
	return sb.String()
}

func (v *includeView) dot() string {
	var sb strings.Builder
	sb.WriteString("digraph includes {\n  rankdir=LR;\n")
	if v.g == nil || !v.g.HasRoot {
		sb.WriteString("}\n")
		return sb.String()
	}
	for _, d := range v.g.Docs {
		if d.Kind == source.KindInline { // the context file, the lockfile: no include leads to it
			continue
		}
		fmt.Fprintf(&sb, "  d%d [label=%s];\n", d.ID, strconv.Quote(v.name(d.ID)))
	}
	for i, e := range v.g.Edges {
		if e.Child != nil {
			fmt.Fprintf(&sb, "  d%d -> d%d [label=%s];\n", e.Parent, *e.Child, strconv.Quote(v.edgeText(e)))
			continue
		}
		label := v.edgeText(e)
		if r := v.reasons[i]; r != "" {
			label += ": " + r
		}
		fmt.Fprintf(&sb, "  x%d [label=%s, shape=box, style=dashed];\n", i, strconv.Quote(v.target(i)))
		fmt.Fprintf(&sb, "  d%d -> x%d [label=%s, style=dashed];\n", e.Parent, i, strconv.Quote(label))
	}
	sb.WriteString("}\n")
	return sb.String()
}

type jsonDoc struct {
	ID       uint32 `json:"id"`
	Kind     string `json:"kind"`
	Display  string `json:"display"`
	Location string `json:"location"`
}

type jsonEdge struct {
	Parent   uint32  `json:"parent"`
	Child    *uint32 `json:"child"`
	Kind     string  `json:"kind"`
	Location string  `json:"location"`
	// Written is the location before variable expansion, when it differs.
	Written   string         `json:"written,omitempty"`
	Variables []jsonVariable `json:"variables,omitempty"`
	Status    string         `json:"status"`
	// Rule is the include:rules entry that dropped a skipped edge.
	Rule   string  `json:"rule,omitempty"`
	Index  int     `json:"index"`
	Path   string  `json:"path"`
	Line   int32   `json:"line"`
	Col    int32   `json:"col"`
	Reason *string `json:"reason"`
	// Inputs are the entry's include:inputs, null when it has none.
	Inputs []jsonInput `json:"inputs"`
	// Assumptions are the server checks the lock entry assumed to pass
	// offline (download_code), null when there are none or no lock entry.
	Assumptions []string `json:"assumptions"`
	// The members below come from the lock entry's resolved fields and are
	// null when it has none: Requested is the reference as written (a
	// component's text after @, a project include's ref), Step the
	// component's resolution step, Version its catalog version.
	Requested       *string `json:"requested"`
	Step            *string `json:"step"`
	Version         *string `json:"version"`
	ResolvedProject *string `json:"resolved_project"`
	ResolvedSHA     *string `json:"resolved_sha"`
	// ResolvedPath is the component's template path or the project file.
	ResolvedPath *string `json:"resolved_path"`
}

// orNull is s as a JSON string, null when empty.
func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// jsonVariable is a variable an include location read; origin is where its
// value came from, absent for an unset one.
type jsonVariable struct {
	Name   string `json:"name"`
	Set    bool   `json:"set"`
	Origin string `json:"origin,omitempty"`
}

// jsonInput is one input an include passes: its name and where its value
// is written.
type jsonInput struct {
	Name string `json:"name"`
	Line int32  `json:"line"`
	Col  int32  `json:"col"`
}

type jsonIncludes struct {
	Root      *uint32    `json:"root"`
	Documents []jsonDoc  `json:"documents"`
	Edges     []jsonEdge `json:"edges"`
}

func (v *includeView) json() jsonIncludes {
	out := jsonIncludes{Documents: []jsonDoc{}, Edges: []jsonEdge{}}
	if v.g == nil {
		return out
	}
	if v.g.HasRoot {
		r := uint32(v.g.Root)
		out.Root = &r
	}
	for _, d := range v.g.Docs {
		out.Documents = append(out.Documents, jsonDoc{ID: uint32(d.ID), Kind: d.Kind.String(), Display: v.name(d.ID), Location: d.Location})
	}
	for i, e := range v.g.Edges {
		je := jsonEdge{
			Parent: uint32(e.Parent), Kind: e.Kind.String(), Location: e.Location, Written: e.Written,
			Status: e.Status.String(), Rule: e.Rule,
			Index: e.Index, Path: e.Path.Dotted(), Line: e.Entry.Start.Line, Col: e.Entry.Start.Col,
		}
		for _, r := range e.Variables {
			jv := jsonVariable{Name: r.Name, Set: r.Set}
			if r.Set {
				jv.Origin = "context" // the only source of include variables
			}
			je.Variables = append(je.Variables, jv)
		}
		if e.Child != nil {
			c := uint32(*e.Child)
			je.Child = &c
		}
		if r := v.reasons[i]; r != "" {
			je.Reason = &r
		}
		if e.Inputs != nil && e.Inputs.Kind() == tree.KindMap {
			je.Inputs = []jsonInput{}
			for k, val := range e.Inputs.Map().All() {
				je.Inputs = append(je.Inputs, jsonInput{Name: tree.KeyString(k), Line: val.Span().Start.Line, Col: val.Span().Start.Col})
			}
		}
		if l := e.Lock; l != nil {
			if len(l.Assumptions) > 0 {
				je.Assumptions = l.Assumptions
			}
			r := l.Resolved
			je.Requested = orNull(r["reference"])
			if l.Type == lock.TypeProjectFile {
				je.Requested = orNull(l.Request.Ref)
			}
			je.Step, je.Version = orNull(r["step"]), orNull(r["version"])
			je.ResolvedProject, je.ResolvedSHA = orNull(r["project"]), orNull(r["sha"])
			je.ResolvedPath = orNull(r["path"])
			if l.Type == lock.TypeProjectFile {
				je.ResolvedPath = orNull(r["file"])
			}
		}
		out.Edges = append(out.Edges, je)
	}
	return out
}
