package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/explain"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/inject"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/simulate"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/gitrepo"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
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
	context  string
	// injections: --injections, the recorded server-side injections.
	injections string
	// stage is the stage dump prints; StageNone for every other command.
	stage prov.Stage
	// locked: --locked, a stale lockfile is an error. offline: --offline,
	// the default stated (no command but lock --allow-network uses the
	// network).
	locked, offline bool
	// contextDigest is the lockfile's context_digest of --context; "" without.
	contextDigest string
	// newSource builds the run's source of external content from the
	// lockfile (nil when there is none), the context and the profile; nil
	// means a lock.Reader. lock sets it to build its Session.
	newSource func(*lock.File, evalctx.Context, gitlabversion.Profile) lock.Source
	// rev is the commit diff --rev reads the configuration, the lockfile and
	// the store from; nil reads the working tree at dir.
	rev *gitrepo.Repo
	// debugStages: --debug-stages, the cost of each stage on stderr. side
	// prefixes its lines: the side of diff, "" elsewhere.
	debugStages bool
	side        string
	// simulate: the pipeline of the context is simulated (session.plan).
	simulate bool
}

// register declares the shared flags on fs.
func (c *config) register(fs *flag.FlagSet) {
	fs.StringVar(&c.dir, "C", ".", "repository root")
	fs.StringVar(&c.file, "f", "", "entry file")
	fs.StringVar(&c.file, "file", "", "entry file")
	fs.StringVar(&c.mode, "mode", "", "pipeline or lint")
	fs.StringVar(&c.format, "format", "", "output format")
	fs.Var(&c.settings, "setting", "NAME=VALUE")
	fs.Var(&c.flags, "feature-flag", "NAME=BOOL")
	fs.StringVar(&c.context, "context", "", "evaluation context file")
	fs.StringVar(&c.injections, "injections", "", "recorded server-side injections file")
	fs.BoolVar(&c.locked, "locked", false, "a stale lockfile is an error")
	fs.BoolVar(&c.offline, "offline", false, "use no network (the default)")
	fs.BoolVar(&c.debugStages, "debug-stages", false, "print the time and the node count of each stage to stderr")
}

// session is one engine run with everything the commands render from.
type session struct {
	res    *engine.Result
	table  render.DocTable
	names  render.DocName
	graph  *explain.Graph
	format string
	prof   gitlabversion.Profile
	// lock serves the run's external content to the include stage;
	// lockFile is the lockfile read, nil when none.
	lock     lock.Source
	lockFile *lock.File
	// entry is the root configuration file, in the repository.
	entry string
	// ectx is the evaluation context, and plan the pipeline it creates, nil
	// unless config.simulate.
	ectx evalctx.Context
	plan *simulate.Plan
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
	if c.mode == "" { // the CI Lint answer is read as CI Lint reads it
		c.mode = "pipeline"
		if c.format == "gitlab" {
			c.mode = "lint"
		}
	}
	mode, err := include.ParseMode(c.mode)
	if err != nil {
		return nil, usagef(c.cmd, "--mode %q: want pipeline or lint", c.mode)
	}
	switch {
	case c.simulate && c.context == "":
		return nil, usagef(c.cmd, "%s needs a context with `pipeline`: give --context FILE", c.cmdName())
	case c.simulate && mode == include.ModeLint:
		return nil, usagef(c.cmd, "%s needs --mode pipeline: --mode lint creates no pipeline", c.cmdName())
	}
	prof, err := c.profile()
	if err != nil {
		return nil, err
	}
	ectx := evalctx.New()
	if c.context != "" {
		data, err := os.ReadFile(c.context)
		if err == nil {
			ectx, err = evalctx.Parse(data)
		}
		if err == nil {
			c.contextDigest, err = lock.ContextDigest(data)
		}
		if err != nil {
			return nil, briefUsagef(c.cmd, "--context %s: %v", c.context, err)
		}
		inv.secrets.add(ectx)
		ectx.Path = filepath.ToSlash(c.context)
		if c.simulate && ectx.Pipeline == nil {
			return nil, briefUsagef(c.cmd, "--context %s: %s needs `pipeline`, the pipeline to simulate", c.context, c.cmdName())
		}
	}
	ectx.Profile = prof
	var injections []inject.Injection
	if c.injections != "" {
		data, err := os.ReadFile(c.injections)
		if err == nil {
			injections, err = inject.Parse(data, prof)
		}
		if err != nil {
			return nil, briefUsagef(c.cmd, "--injections %s: %v", c.injections, err)
		}
	}
	var (
		resolver source.Resolver
		lf       *lock.File
		lockDir  = c.dir
	)
	if c.rev != nil {
		resolver = c.rev
		if lf, lockDir, err = revLock(inv.ctx, c.rev); err != nil {
			return nil, err
		}
		if lockDir != "" {
			defer func() { _ = os.RemoveAll(lockDir) }()
		}
	} else {
		if lf, err = lock.Read(c.dir); err != nil {
			return nil, failf("%v", err)
		}
		wt, err := source.NewWorktree(c.dir)
		if err != nil {
			return nil, failf("-C %s: %v", c.dir, errors.Unwrap(err))
		}
		defer func() { _ = wt.Close() }()
		resolver = wt
	}
	if _, err := source.Local(inv.ctx, resolver, entry); err != nil {
		var se *source.Error
		if errors.As(err, &se) && (errors.Is(err, source.ErrNotFound) || errors.Is(err, source.ErrEscapesRoot) ||
			errors.Is(err, source.ErrNotCanonical) || errors.Is(err, source.ErrNotRegular)) {
			return nil, failf("entry file %s: %s", entry, entryReason(se))
		}
		return nil, failf("entry file %s: %v", entry, err)
	}
	var src lock.Source
	if c.newSource != nil {
		src = c.newSource(lf, ectx, prof)
	} else {
		src = lock.NewReader(lockDir, lf, c.locked && c.stale(lf) != "")
	}
	opts := engine.Options{Entry: filepath.ToSlash(entry), Mode: mode, Resolver: resolver, Profile: prof, Context: &ectx, Stop: stop, External: src, Injections: injections}
	var timer *stageTimer
	if c.debugStages {
		timer = newStageTimer(inv.env.Now)
		opts.Observe = timer.observe
	}
	res := engine.Run(inv.ctx, opts)
	t := docTable{reg: res.Registry, graph: res.Graph}
	s := &session{res: res, table: t, names: render.DocNames(t), graph: explainGraph(res), format: c.format, entry: filepath.ToSlash(entry), prof: prof, lock: src, lockFile: lf, ectx: ectx}
	if r, ok := src.(*lock.Reader); ok && lf != nil {
		c.lockDiagnostics(s, r)
	}
	if c.simulate {
		end := func() {}
		if timer != nil {
			end = timer.observe(prov.StageSimulate)
		}
		s.plan = simulate.Run(res, simulate.Options{Context: ectx, Label: "--context " + c.context, Files: func() ([]string, error) {
			files := slices.Clone(ectx.ExistingFiles)
			if files == nil {
				lister, ok := resolver.(source.Lister)
				if !ok {
					return nil, errors.New("this source cannot list its files")
				}
				var err error
				if files, err = lister.ListLocal(inv.ctx); err != nil {
					return nil, err
				}
			}
			slices.Sort(files)
			return files, nil
		}})
		end()
	}
	if timer != nil {
		timer.print(inv.stderr, c.side, res)
	}
	c.stateInjections(s)
	return s, nil
}

// stateInjections says what happened to server-side injections (TOOL003): the
// commands that give a verdict say they were not applied, and every command
// that applied a file says that GitLab was not asked. It changes no exit code.
func (c *config) stateInjections(s *session) {
	_, applied := s.res.Snapshot(prov.StageInjected)
	var msg string
	switch {
	case applied && c.injections != "":
		msg = "server-side injections of --injections " + c.injections + " were applied as the file says; the tool does not check that GitLab would inject the same"
	case c.cmd != "check" && c.cmd != "simulate" && c.stage != prov.StageInjected:
		return
	case c.injections != "":
		msg = "server-side injections of --injections " + c.injections + " were not applied: the run stopped before stage 5b"
	default:
		msg = "server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given"
	}
	s.res.Diags.Add(diag.New(diag.TOOLInjections, prov.Path{}, nil).WithStage(prov.StageInjected).WithMessage(msg))
}

// cmdName is what asked for a simulation.
func (c *config) cmdName() string {
	if c.cmd == "explain" {
		return "explain --why-not"
	}
	return c.cmd
}

// lockDiagnostics reports what the lockfile says about the run: stale
// (SRC009, or SRC010 under --locked), and its unused entries (SRC011, info or
// a warning under --locked) when the include stage saw every request. The
// exit code is recomputed with them.
func (c *config) lockDiagnostics(s *session, r *lock.Reader) {
	lf := s.lockFile
	complete := includeComplete(s.res)
	stale := diag.SRCLockStale
	if c.locked {
		stale = diag.SRCLockStaleRefused
	}
	add := func(d diag.Diagnostic) { s.res.Diags.Add(d.WithStage(prov.StageIncluded)) }
	if why := c.stale(lf); why != "" {
		add(diag.New(stale, prov.Path{}, nil).WithMessagef("%s; run gitlab-ci-tool lock to resolve it again", why))
	}
	seen := map[string]bool{}
	for _, d := range s.res.Registry.Docs() {
		key := lock.Template(d.Location).Key()
		e := lf.Entry(key)
		if d.Kind != source.KindTemplate || e == nil || seen[key] {
			continue
		}
		seen[key] = true
		r.Use(key)
		if lock.TemplateStale(e) {
			add(diag.New(stale, prov.Path{}, nil).WithMessagef("%s: the bundled template differs from the one locked (%s); the bundle is used; run gitlab-ci-tool lock", key, e.Digest))
		}
	}
	if complete {
		for _, e := range r.Unused() {
			d := diag.New(diag.SRCLockUnused, prov.Path{}, nil).WithMessagef("%s: no request of the analysis uses this lock entry; gitlab-ci-tool lock removes it", e.Key)
			if c.locked {
				d = d.WithSeverity(diag.SeverityWarning)
			}
			add(d)
		}
	}
	s.res.ExitCode = s.res.Diags.ExitCode(s.res.Complete)
}

// stale says why lf is stale for the pin and the context, "" when it is not.
func (c *config) stale(lf *lock.File) string {
	if lf == nil {
		return ""
	}
	if why := lf.Stale(gitlabversion.Current, c.contextDigest); len(why) > 0 {
		return lock.FileName + " is stale: " + strings.Join(why, "; ")
	}
	return ""
}

// includeComplete reports whether the include stage ran and saw every
// request: no error and nothing incomplete up to it.
func includeComplete(res *engine.Result) bool {
	if res.Graph == nil {
		return false
	}
	for _, d := range res.Diags.All() {
		if d.Stage <= prov.StageIncluded && (d.IsError() || d.Code.Info().Incomplete) {
			return false
		}
	}
	return true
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
// stages that ran (check: stages 1–8; dump, trace, explain: 1–6).
func exitFor(s *session) int { return s.res.ExitCode }

// unrenderable turns err into a diagnostic when it says a value has no
// rendering equal to GitLab's (render.ErrUnrepresentable): the output is not
// checked, and exit code 0 becomes 2. Any other error is returned.
func (s *session) unrenderable(stage prov.Stage, err error, code int) (int, error) {
	if !errors.Is(err, render.ErrUnrepresentable) {
		return code, err
	}
	s.res.Diags.Add(diag.Unsupported("yaml.typed-keys", stage, prov.Path{}, nil).
		WithMessagef("the configuration cannot be printed as GitLab prints it: %v", err))
	if code == diag.ExitValid {
		code = diag.ExitIncomplete
	}
	return code, nil
}

// envelope writes data wrapped in the JSON envelope of command.
func envelope(inv *invocation, s *session, command string, data []byte) {
	_, _ = inv.stdout.Write(render.JSONEnvelope(command, data, s.res.Diags.All(), s.names))
}

// revLock reads the lockfile of the commit rev (nil when it has none) and
// copies the store objects its entries name into a temporary directory, the
// store the run reads (lock.Reader reads a directory); the caller removes
// it. dir is "" when there is no lockfile.
func revLock(ctx context.Context, rev *gitrepo.Repo) (lf *lock.File, dir string, err error) {
	f, err := source.Local(ctx, rev, lock.FileName)
	if errors.Is(err, source.ErrNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", failf("%s at %s: %v", lock.FileName, rev.Commit, err)
	}
	if lf, err = lock.Parse(f.Bytes); err != nil {
		return nil, "", failf("%v", &lock.FormatError{Path: lock.FileName, Msg: err.Error()})
	}
	if dir, err = os.MkdirTemp("", "gitlab-ci-tool-store-"); err != nil {
		return nil, "", failf("%v", err)
	}
	for _, e := range lf.Entries {
		name := path.Join(lock.StoreDir, strings.TrimPrefix(e.Digest, "sha256:"))
		obj, err := source.Local(ctx, rev, name)
		if e.Digest == "" || err != nil {
			continue // a missing object is the reader's SRC error
		}
		full := filepath.Join(dir, filepath.FromSlash(name))
		err = os.MkdirAll(filepath.Dir(full), 0o700)
		if err == nil {
			err = os.WriteFile(full, obj.Bytes, 0o600)
		}
		if err != nil {
			_ = os.RemoveAll(dir)
			return nil, "", failf("%v", err)
		}
	}
	return lf, dir, nil
}
