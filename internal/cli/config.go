package cli

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/entryrewrite"
	"github.com/chussenot/gitlab-ci-tool/internal/explain"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// config holds the flags every configuration command shares.
type config struct {
	cmd      string
	dir      string
	file     string
	mode     string
	format   string
	settings multiFlag
	flags    multiFlag
}

// register declares the shared flags on fs.
func (c *config) register(fs *flag.FlagSet) {
	fs.StringVar(&c.dir, "C", ".", "repository root")
	fs.StringVar(&c.file, "f", "", "entry file")
	fs.StringVar(&c.file, "file", "", "entry file")
	fs.StringVar(&c.mode, "mode", "pipeline", "pipeline or lint")
	fs.StringVar(&c.format, "format", "", "output format")
	fs.Var(&c.settings, "setting", "NAME=VALUE")
	fs.Var(&c.flags, "feature-flag", "NAME=BOOL")
}

// session is one engine run with everything the commands render from.
type session struct {
	res    *engine.Result
	table  render.DocTable
	names  render.DocName
	graph  *explain.Graph
	format string
	prof   gitlabversion.Profile
}

// profile builds the GitLab profile from --setting and --feature-flag.
func (c *config) profile() (gitlabversion.Profile, error) {
	prof := gitlabversion.DefaultProfile()
	for _, s := range c.settings {
		name, value, ok := strings.Cut(s, "=")
		if !ok || name == "" {
			return prof, usagef(c.cmd, "--setting %q: want NAME=VALUE", s)
		}
		var err error
		if prof, err = prof.WithSetting(name, value); err != nil {
			return prof, usagef(c.cmd, "--setting: %v", err)
		}
	}
	for _, s := range c.flags {
		name, value, ok := strings.Cut(s, "=")
		if !ok || name == "" {
			return prof, usagef(c.cmd, "--feature-flag %q: want NAME=BOOL", s)
		}
		if _, known := prof.FeatureFlags[name]; !known {
			return prof, usagef(c.cmd, "--feature-flag: unknown feature flag %q (known: %s)", name, strings.Join(sortedKeys(prof.FeatureFlags), ", "))
		}
		on, err := strconv.ParseBool(value)
		if err != nil {
			return prof, usagef(c.cmd, "--feature-flag %s: %q is not a boolean (true or false)", name, value)
		}
		prof = prof.WithFeatureFlag(name, on)
	}
	return prof, nil
}

// run checks the flags, opens the working tree, checks the entry file exists
// and runs the engine up to stop (prov.StageNone: every stage).
func (c *config) run(inv *invocation, pos []string, stop prov.Stage) (*session, error) {
	if len(pos) > 1 {
		return nil, usagef(c.cmd, "too many arguments: %s", strings.Join(pos[1:], " "))
	}
	entry := c.file
	if len(pos) == 1 {
		if entry != "" && entry != pos[0] {
			return nil, usagef(c.cmd, "the entry file is given twice: %q and %q", entry, pos[0])
		}
		entry = pos[0]
	}
	if entry == "" {
		entry = include.DefaultEntry
	}
	mode, err := include.ParseMode(c.mode)
	if err != nil {
		return nil, usagef(c.cmd, "--mode %q: want pipeline or lint", c.mode)
	}
	prof, err := c.profile()
	if err != nil {
		return nil, err
	}
	wt, err := source.NewWorktree(c.dir)
	if err != nil {
		return nil, failf("-C %s: %v", c.dir, errors.Unwrap(err))
	}
	defer func() { _ = wt.Close() }()
	if _, err := source.Local(inv.ctx, wt, entry); err != nil {
		var se *source.Error
		if errors.As(err, &se) && (errors.Is(err, source.ErrNotFound) || errors.Is(err, source.ErrEscapesRoot) ||
			errors.Is(err, source.ErrNotCanonical) || errors.Is(err, source.ErrNotRegular)) {
			return nil, failf("entry file %s: %s", entry, entryReason(se))
		}
		return nil, failf("entry file %s: %v", entry, err)
	}
	res := engine.Run(inv.ctx, engine.Options{Entry: filepath.ToSlash(entry), Mode: mode, Resolver: wt, Profile: prof, Stop: stop})
	t := docTable{reg: res.Registry, graph: res.Graph}
	return &session{res: res, table: t, names: render.DocNames(t), graph: explainGraph(res), format: c.format, prof: prof}, nil
}

func entryReason(e *source.Error) string {
	switch {
	case errors.Is(e, source.ErrNotFound):
		return "no such file"
	case errors.Is(e, source.ErrEscapesRoot):
		return "outside the repository root"
	case errors.Is(e, source.ErrNotRegular):
		return "not a regular file"
	default:
		return "not a path inside the repository root"
	}
}

// checkFormat resolves the --format flag against the formats a command
// accepts; the first is the default. "yaml" is accepted for "text" and "tree"
// for "text" where the command lists them as synonyms through aliases.
func (c *config) checkFormat(allowed []string, aliases map[string]string) (string, error) {
	f := c.format
	if f == "" {
		return allowed[0], nil
	}
	if a, ok := aliases[f]; ok {
		f = a
	}
	for _, a := range allowed {
		if a == f {
			return f, nil
		}
	}
	return "", usagef(c.cmd, "--format %q: want %s", c.format, strings.Join(allowed, ", "))
}

// emitDiagnostics writes the diagnostics to standard error in text mode.
func emitDiagnostics(inv *invocation, s *session) {
	if text := render.Diagnostics(s.res.Diags.All(), s.names); text != "" {
		fmt.Fprint(inv.stderr, text)
	}
}

// docTable adapts the registry and the include graph to render.DocTable.
type docTable struct {
	reg   *source.Registry
	graph *include.Graph
}

func (t docTable) DocInfos() []render.DocInfo {
	docs := t.reg.Docs()
	out := make([]render.DocInfo, 0, len(docs))
	for _, d := range docs {
		info := render.DocInfo{ID: d.ID, Kind: d.Kind.String(), Display: d.Display, Digest: d.Digest}
		if info.Display == "" {
			info.Display = d.Location
		}
		if t.graph != nil {
			if i := t.graph.EdgeOf(d.ID); i >= 0 {
				e := t.graph.Edges[i]
				info.IncludedBy = &render.DocEdge{Parent: e.Parent, Entry: e.Entry, Index: e.Index}
			}
		}
		out = append(out, info)
	}
	return out
}

// noDoc is the child of an edge whose document was not loaded: it matches no
// document, so the edge keeps its index in explain.Graph.Edges.
const noDoc = prov.DocID(math.MaxUint32)

// explainGraph fills explain.Graph from the registry and the include graph.
func explainGraph(res *engine.Result) *explain.Graph {
	g := &explain.Graph{Docs: res.Registry.Docs()}
	if res.Graph != nil {
		for _, e := range res.Graph.Edges {
			child := noDoc
			if e.Child != nil {
				child = *e.Child
			}
			g.Edges = append(g.Edges, explain.Edge{Parent: e.Parent, Child: child, Entry: e.Entry, Index: e.Index})
		}
	}
	return g
}

// exitFor is the exit code of a configuration command: the verdict of the
// stages that ran.
func exitFor(s *session) int { return s.res.ExitCode }

// envelope writes data wrapped in the JSON envelope of command.
func envelope(inv *invocation, s *session, command string, data []byte) {
	_, _ = inv.stdout.Write(render.JSONEnvelope(command, data, s.res.Diags.All(), s.names))
}

// noteTypedRewrites records, for the commands that report on the merged
// configuration (check, dump --stage merged), that GitLab's typed entries may rewrite
// some of its keys in place, which this slice does not reproduce. The
// diagnostic is the tool's own (TOOL001, not reported by GitLab) and makes the
// result incomplete.
func noteTypedRewrites(res *engine.Result) {
	merged := res.Merged()
	if merged == nil {
		return
	}
	keys := entryrewrite.Keys(merged)
	if len(keys) == 0 {
		return
	}
	d := diag.Unsupported("entry.framework", prov.StageMerged, prov.Path{}, nil).WithMessage(
		"GitLab rewrites " + strings.Join(keys, ", ") + " in place when it validates the entries of the configuration, " +
			"and entry validation is not implemented yet: the merged configuration can differ from GitLab's merged YAML there")
	res.Diags.Add(d)
	res.Complete = false
	res.ExitCode = res.Diags.ExitCode(res.Complete)
}
