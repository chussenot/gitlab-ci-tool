package entry

import (
	"fmt"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// session is the state of one Run.
type session struct {
	profile  gitlabversion.Profile
	tools    []diag.Diagnostic
	toolSeen map[string]bool
	crash    *diag.Diagnostic // the first Crash
}

// unsupported records one TOOL diagnostic for what the tool does not check at
// n's attribute attr ("config" for the node itself).
func (s *session) unsupported(n *Node, c Check, attr string) {
	feature, what := c.skip, c.what
	id := fmt.Sprintf("%p\x00%s\x00%s", n, attr, feature)
	if s.toolSeen[id] {
		return
	}
	if s.toolSeen == nil {
		s.toolSeen = map[string]bool{}
	}
	s.toolSeen[id] = true
	path, value, where := n.path, n.config, n.Location()
	if attr != "config" {
		value = n.attr(attr)
		where += " " + attr
		if n.attrInConfig(attr) {
			path = path.Key(attr)
		}
	}
	if c.crash && !n.uncertain() {
		if s.crash == nil {
			d := diag.Crash(diag.YAMLBinaryJoin, prov.StageComposed, path, spanOf(value, n.config), "Encoding::CompatibilityError", where+": "+what)
			s.crash = &d
		}
		return
	}
	d := diag.Unsupported(feature, prov.StageComposed, path, spanOf(value, n.config))
	s.tools = append(s.tools, d.WithMessage(fmt.Sprintf("%s: %s is not checked (unsupported feature %s): the analysis is incomplete from here", where, what, feature)))
}

// Options place and configure one Run.
type Options struct {
	// Profile holds the settings and feature flags; the zero value means
	// gitlabversion.DefaultProfile().
	Profile gitlabversion.Profile
	// Metadata is the entry's own metadata (Root.new(config, **metadata), or
	// what a declaration would give a child entry).
	Metadata map[string]any
	// Ancestors and Key place the entry below synthetic parents, to run one
	// keyword's class alone: Ancestors are the keys of the entries above it,
	// below the root ("jobs", "build"), Key is its own key ("stage"). The
	// entry is then built by a factory (a null config makes it unspecified)
	// and composed with the synthetic root as deps. With neither, the entry
	// is the root, built like Root.new(config) and composed with itself as
	// deps.
	Ancestors []string
	Key       string
	// Path is where config is in the merged tree.
	Path prov.Path
}

// Result is the outcome of Run.
type Result struct {
	// Root is the entry Run built, for reading values (nil when Raised).
	Root *Node
	// Errors and Warnings are GitLab's errors and warnings in GitLab's order,
	// not de-duplicated: KEY diagnostics in the GitLab view, Certain as design
	// D5 rules. An error a node holds through inheritance has the holders
	// as Related.
	Errors, Warnings []diag.Diagnostic
	// Tools are the TOOL diagnostics of what the tool does not check, in the
	// order they were met.
	Tools []diag.Diagnostic
	// Crash is the first point where GitLab raises an error nothing rescues
	// (diag.YAMLBinaryJoin), nil for none: Errors and Warnings are then the
	// tool's own findings.
	Crash *diag.Diagnostic
	// Raised is true when the composition raised (InheritError): Errors holds
	// that one message, there are no warnings and no value.
	Raised bool
}

// Run builds the entry def from config, validates and composes it, as
// Gitlab::Ci::Config builds Entry::Root (or, with Options.Ancestors and Key,
// as a parent would build one child).
func Run(def *Def, config *tree.Node, o Options) (res *Result) {
	prof := o.Profile
	if prof.MaxIncludes == 0 {
		prof = gitlabversion.DefaultProfile()
	}
	s := &session{profile: prof}
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		e, ok := p.(raised)
		if !ok {
			panic(p)
		}
		d := diag.New(diag.KEYInheritConflict, e.path, nil).WithGitLab(e.msg).WithMessage(e.msg)
		if c := s.crash; c != nil {
			// GitLab reads an entry's messages after the entries before it are
			// composed: which of the two raises first is not known.
			d.Certain = false
			s.tools = append(s.tools, diag.Unsupported(c.Code.Info().Crash, c.Stage, c.Path, c.Span).WithMessage(c.Message))
		}
		res = &Result{Errors: []diag.Diagnostic{d}, Tools: s.tools, Raised: true}
	}()

	sp := Spec{Def: def, Value: config, Path: o.Path, Metadata: o.Metadata}
	var n, deps *Node
	if len(o.Ancestors) == 0 && o.Key == "" {
		n = s.fabricate(nil, def, config, sp, nil, true)
		deps = n
	} else {
		deps = &Node{def: ancestorDef, s: s, specified: true}
		parent := deps
		for _, k := range o.Ancestors {
			parent = &Node{def: ancestorDef, s: s, key: SymKey(k), parent: parent, specified: true}
		}
		if o.Key != "" {
			sp.Key = SymKey(o.Key)
		}
		n = s.create(parent, sp)
	}
	n.compose(deps)

	res = &Result{Root: n, Tools: s.tools, Crash: s.crash}
	n.reports(nil, func(r report) { res.Errors = append(res.Errors, r.diagnostic()) })
	n.warningReports(nil, func(r report) { res.Warnings = append(res.Warnings, r.diagnostic()) })
	return res
}

// ancestorDef is the class of the synthetic parents of Options.Ancestors.
var ancestorDef = &Def{Name: "Ancestor"}

// Complete reports whether the tool checked everything (no TOOL diagnostic)
// and GitLab does not crash.
func (r *Result) Complete() bool { return len(r.Tools) == 0 && r.Crash == nil }

// Value returns the root entry's value, nil when Raised.
func (r *Result) Value() *tree.Node {
	if r.Root == nil {
		return nil
	}
	return r.Root.Value()
}

// Messages returns GitLab's errors (Config#errors) as text.
func (r *Result) Messages() []string { return texts(r.Errors) }

// WarningMessages returns GitLab's warnings (Config#warnings) as text.
func (r *Result) WarningMessages() []string { return texts(r.Warnings) }

// Diagnostics returns every diagnostic: the crash, whatever GitLab found before
// it being lost, then errors, warnings and TOOL. Add them
// to a diag.List in this order: List.Add makes every diagnostic added after
// an Incomplete code uncertain, and Result has already marked certainty as
// design D5 rules.
func (r *Result) Diagnostics() []diag.Diagnostic {
	var out []diag.Diagnostic
	if r.Crash != nil {
		out = append(out, *r.Crash)
	}
	out = append(append(append(out, r.Errors...), r.Warnings...), r.Tools...)
	return out
}

func texts(ds []diag.Diagnostic) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.GitLab
	}
	return out
}
