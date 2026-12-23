// Upstream: lib/gitlab/ci/config.rb
// Upstream: lib/gitlab/ci/yaml_processor.rb

package engine

import (
	"context"
	"fmt"
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/edgestages"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/extends"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/inject"
	"github.com/chussenot/gitlab-ci-tool/internal/interp"
	"github.com/chussenot/gitlab-ci-tool/internal/logic"
	"github.com/chussenot/gitlab-ci-tool/internal/normalize"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/reference"
	"github.com/chussenot/gitlab-ci-tool/internal/sanitize"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// Mode selects which GitLab entry point is reproduced: pipeline creation (the
// default) or the static CI Lint. See include.Mode.
type Mode = include.Mode

// The modes.
const (
	ModePipeline = include.ModePipeline
	ModeLint     = include.ModeLint
)

// Options is one run's input.
type Options struct {
	// Entry is the configuration file, relative to the repository root; ""
	// means include.DefaultEntry.
	Entry string
	// Mode is pipeline (the zero value) or lint.
	Mode Mode
	// Resolver is the only way documents are read. Required.
	Resolver source.Resolver
	// Context is the evaluation context. Nil means evalctx.New(). Its Profile
	// holds the limits and settings; Profile below overrides it when set.
	Context *evalctx.Context
	// Profile, when not the zero value (MaxIncludes 0), replaces
	// Context.Profile.
	Profile gitlabversion.Profile
	// Stop is the last stage to run: StageLoaded, StageIncluded,
	// StageExtended, StageReferenced, StageMerged, StageInjected, StageComposed (the entry
	// stage) or StageLogic. StageNone runs every stage (up to StageLogic in
	// this slice; stage 7 needs no run, see doc.go).
	Stop prov.Stage
	// Instance is the identity written into include metadata; the zero value
	// means include.CompatInstance.
	Instance include.Instance
	// External serves the content of project, remote and component
	// includes: the lockfile (include.Options.External). Nil means a
	// lockfile without entries; the engine never uses the network.
	External lock.Source
	// Injections are the recorded server-side injections of stage 5b
	// (inject.Parse); none by default.
	Injections []inject.Injection
	// Observe, when set, is called when a stage starts, and the function it
	// returns when the stage ends: the caller's clock, as the engine reads
	// none. StageLoaded starts and ends inside StageIncluded, once per load;
	// StageLogic runs a second time to build Result.Builds.
	Observe func(prov.Stage) (end func())
}

// Snapshot is the configuration after one stage.
type Snapshot struct {
	Stage prov.Stage
	Root  *tree.Node
}

// Result is one run's outcome.
type Result struct {
	// Snapshots holds the root after each stage that ran and produced one,
	// in stage order: loaded (the entry document), included, extended,
	// referenced, merged, injected (only with Options.Injections or when Stop
	// is that stage), composed (keyword.Composed: stages, variables,
	// workflow, jobs), normalized ({stages, jobs}: the normalised jobs, kept
	// when the normaliser reported no error).
	Snapshots []Snapshot
	// Registry holds every document read, indexed by DocID.
	Registry *source.Registry
	// Graph is the include graph; nil when Stop is StageLoaded.
	Graph *include.Graph
	// IncludesFiltered is Config#any_includes_fully_filtered_by_rules?
	// (include.Result.FullyFilteredByRules).
	IncludesFiltered bool
	// Diags holds every diagnostic in GitLab's evaluation order, with the
	// GitLab-view and certainty marks applied.
	Diags *diag.List
	// Entry is the entry stage's result (stage 6); nil when it did not run.
	Entry *entry.Result
	// Normalized is the normaliser's result (stage 7); nil when it did not
	// run (the entry stage raised or reported an error).
	Normalized *normalize.Result
	// Builds is Result#builds, one build_attributes hash per normalised job
	// (an Array); nil unless every stage ran and GitLab's result is valid,
	// or when a job holds a key of EE code (a TOOL diagnostic).
	Builds *tree.Node
	// Last is the last stage that ran.
	Last prov.Stage
	// Complete is false when an unsupported feature, an unreadable source or
	// an internal error was met: the result may differ from GitLab's.
	Complete bool
	// ExitCode is Diags.ExitCode(Complete): the verdict of the stages that
	// ran.
	ExitCode int

	// gitlabMerged is the merged snapshot with the in-place rewrites of the
	// entries Config#jobs reads (keyword.InPlace), once stage 6 ran.
	gitlabMerged *tree.Node
}

// Snapshot returns the root after stage s, and whether that stage ran and
// produced one.
func (r *Result) Snapshot(s prov.Stage) (*tree.Node, bool) {
	for _, sn := range r.Snapshots {
		if sn.Stage == s {
			return sn.Root, true
		}
	}
	return nil, false
}

// Failed reports that GitLab's Config raised: a stage 1–5 error is in the
// GitLab view (Diags.Fatal), the entry stage raised (an InheritError), or
// GitLab crashed in any stage (diag.Info.Crash). The
// configuration then has that one error and no merged value, stages, jobs or
// include metadata.
func (r *Result) Failed() bool {
	if r.Entry != nil && r.Entry.Raised {
		return true
	}
	d, ok := r.Diags.Fatal()
	return ok && (d.Stage <= prov.StageMerged || d.Code.Info().Crash != "")
}

// Merged returns GitLab's merged configuration (Config#to_hash, the source of
// merged_yaml): the merged snapshot (the injected one when there are recorded
// injections) when stages 1–5 ran and none failed, with
// the in-place rewrites of stage 6 when it ran and reported no error; nil
// when the run failed or stopped earlier.
func (r *Result) Merged() *tree.Node {
	if r.Failed() {
		return nil
	}
	if r.gitlabMerged != nil {
		return r.gitlabMerged
	}
	if root, ok := r.Snapshot(prov.StageInjected); ok {
		return root
	}
	root, _ := r.Snapshot(prov.StageMerged)
	return root
}

// Composed returns the entry stage's output (keyword.Composed), nil when it
// did not run or raised.
func (r *Result) Composed() *tree.Node {
	root, _ := r.Snapshot(prov.StageComposed)
	return root
}

// run is the state of one Run.
type run struct {
	ctx      context.Context
	opts     Options
	prof     gitlabversion.Profile
	res      *Result
	internal bool
}

// Run runs the stages in GitLab's order on opts.Entry and returns every
// snapshot kept, the documents, the include graph and the diagnostics. It never
// panics: a panic in a stage is recorded as TOOL002 and ends the run.
func Run(ctx context.Context, opts Options) *Result {
	if ctx == nil {
		ctx = context.Background()
	}
	// A Profile without ci_max_includes is the zero value, as in include.
	prof := opts.Profile
	if prof.MaxIncludes == 0 && opts.Context != nil {
		prof = opts.Context.Profile
	}
	if prof.MaxIncludes == 0 {
		prof = gitlabversion.DefaultProfile()
	}
	if opts.Entry == "" {
		opts.Entry = include.DefaultEntry
	}
	r := &run{ctx: ctx, opts: opts, prof: prof, res: &Result{Registry: &source.Registry{}, Diags: &diag.List{Lint: opts.Mode == include.ModeLint}}}
	r.stages()
	res := r.res
	if c := opts.Context; c != nil && opts.Mode != include.ModeLint && c.VariablesError != "" {
		// Not an error of the configuration, which GitLab does not read then.
		res.Diags.Add(diag.Unsupported("simulate", max(res.Last, prov.StageLoaded), prov.Path{}, nil).
			WithMessage(refusedVariables(c)))
	}
	if opts.Mode == include.ModeLint {
		res.Diags.CheckLintAnswer(prof.MaxWarnings)
	}
	res.Complete = !r.internal && !res.Diags.Incomplete() && res.Complete
	res.ExitCode = res.Diags.ExitCode(res.Complete)
	return res
}

// refusedVariables quotes c.VariablesError as GitLab shows it on the pipeline,
// or says that the text quoted is not that one.
func refusedVariables(c *evalctx.Context) string {
	const msg = "GitLab creates no pipeline with the variables of this context, whatever the configuration"
	var secrets vars.Collection
	for _, v := range c.Variables {
		if v.Masked {
			secrets = append(secrets, vars.Variable{Key: v.Name, Value: v.Value, Masked: true})
		}
	}
	// Scrubbed first, as simulate does: the sanitizer changes what a value may hold.
	text := vars.Scrub(c.VariablesError, secrets)
	if _, ok := sanitize.Sanitize(c.VariablesError); !ok {
		return msg + ". GitLab shows its error sanitized, which the tool does not reproduce; before that it is: " + text
	}
	shown, _ := sanitize.Sanitize(text)
	return msg + ": " + shown
}

// stopAfter reports whether the run ends after stage s.
func (r *run) stopAfter(s prov.Stage) bool {
	return (r.opts.Stop != prov.StageNone && s >= r.opts.Stop) || r.ctx.Err() != nil
}

// guard runs f as stage s, turning a panic into a TOOL002 diagnostic. It
// reports whether f returned normally.
func (r *run) guard(s prov.Stage, f func()) (ok bool) {
	defer r.observe(s)()
	defer func() {
		if p := recover(); p != nil {
			r.internal = true
			r.res.Diags.Add(diag.Internal(s, fmt.Errorf("panic in stage %s: %v", s, p)))
			ok = false
		}
	}()
	f()
	r.res.Last = s
	return true
}

// observe calls Options.Observe.
func (r *run) observe(s prov.Stage) (end func()) {
	if r.opts.Observe == nil {
		return func() {}
	}
	return r.opts.Observe(s)
}

func (r *run) keep(s prov.Stage, root *tree.Node) {
	r.res.Snapshots = append(r.res.Snapshots, Snapshot{Stage: s, Root: root})
}

func (r *run) stages() {
	res := r.res
	res.Complete = true
	if r.opts.Stop == prov.StageLoaded {
		r.guard(prov.StageLoaded, r.loadEntry)
		return
	}

	// Stages 1 and 2: the include stage loads every document itself.
	var root *tree.Node
	loaded := map[prov.DocID]*tree.Node{}
	var ctxFile *source.Document // the context file, when it gives inputs
	loader := include.ArgsLoaderFunc(func(doc *source.Document, args interp.Args) (*tree.Node, []diag.Diagnostic) {
		if ctxFile != nil { // doc is the root: its includes come after
			if id := res.Registry.Register(*ctxFile).ID; id != contextDoc {
				panic(fmt.Sprintf("engine: the context file is document %d, its inputs are positioned in %d", id, contextDoc))
			}
			ctxFile = nil
		}
		end := r.observe(prov.StageLoaded)
		n, ds := interp.Load(doc, args, r.prof)
		end()
		if _, seen := loaded[doc.ID]; !seen {
			loaded[doc.ID] = n
		}
		return n, ds
	})
	if !r.guard(prov.StageIncluded, func() {
		io := include.Options{
			Entry: r.opts.Entry, Mode: r.opts.Mode, Resolver: r.opts.Resolver, Loader: loader,
			Profile: r.prof, Registry: res.Registry, Diags: res.Diags, Instance: r.opts.Instance,
			External: r.opts.External,
		}
		if c := r.opts.Context; c != nil {
			facts := *c
			if r.opts.Mode == include.ModeLint {
				facts = c.WithoutPipeline()
			}
			io.Variables = vars.Builder{Context: facts}.Include()
			io.Facts = &facts
			if r.opts.Mode != include.ModeLint { // CI Lint takes none
				in, file, err := pipelineInputs(c)
				if err != nil {
					panic(err) // evalctx.Parse accepted it as JSON: an internal error
				}
				io.Inputs, ctxFile = in, file
			}
		}
		inc := include.Process(r.ctx, io)
		res.Graph = inc.Graph
		res.IncludesFiltered = inc.FullyFilteredByRules
		res.Complete = inc.Complete
		root = inc.Root
	}) {
		return
	}
	if g := res.Graph; g != nil && g.HasRoot {
		if n := loaded[g.Root]; n != nil {
			r.keep(prov.StageLoaded, n)
		}
	}
	if root == nil {
		return
	}
	r.keep(prov.StageIncluded, root)
	if r.stopAfter(prov.StageIncluded) {
		return
	}

	// Stage 3: extends.
	if !r.guard(prov.StageExtended, func() {
		var ds []diag.Diagnostic
		root, ds = extends.Resolve(root, r.prof)
		res.Diags.AddAll(ds...)
	}) {
		return
	}
	r.keep(prov.StageExtended, root)
	if r.stopAfter(prov.StageExtended) {
		return
	}

	// Stage 4: !reference.
	if !r.guard(prov.StageReferenced, func() {
		var ds []diag.Diagnostic
		root, ds = reference.Resolve(root, r.prof)
		res.Diags.AddAll(ds...)
	}) {
		return
	}
	r.keep(prov.StageReferenced, root)
	if r.stopAfter(prov.StageReferenced) {
		return
	}

	// Stage 5: edge stages.
	if !r.guard(prov.StageMerged, func() { root = edgestages.Inject(root) }) {
		return
	}
	r.keep(prov.StageMerged, root)
	if r.stopAfter(prov.StageMerged) || r.Failed() {
		return
	}

	// Stage 5b: recorded server-side injections. Without any, the snapshot is
	// kept only when asked for.
	if inj := r.opts.Injections; len(inj) > 0 || r.opts.Stop == prov.StageInjected {
		if !r.guard(prov.StageInjected, func() {
			docs := make([]prov.DocID, len(inj))
			for i, in := range inj {
				docs[i] = res.Registry.Register(source.Document{Kind: source.KindInjected,
					Location: in.Label(), Display: in.Label(), Bytes: in.Bytes}).ID
			}
			root = inject.Apply(root, inj, docs)
		}) {
			return
		}
		r.keep(prov.StageInjected, root)
		if r.stopAfter(prov.StageInjected) {
			return
		}
	}

	// Stage 6: the entries. Its derivations are StageComposed, so the
	// rewritten merged is not a snapshot of the merged stage.
	var er *entry.Result
	if !r.guard(prov.StageComposed, func() {
		er = entry.Run(keyword.Root, root, entry.Options{Profile: r.prof})
		res.Entry = er
		// The crash, errors, warnings, then TOOL: List.Add marks what follows a TOOL
		// uncertain, and the entry result has marked its own.
		res.Diags.AddAll(er.Diagnostics()...)
		res.gitlabMerged = keyword.InPlace(root, er)
	}) {
		return
	}
	if er.Crash != nil {
		return
	}
	comp := keyword.Composed(er)
	if comp != nil {
		r.keep(prov.StageComposed, comp)
	}
	if r.stopAfter(prov.StageComposed) {
		return
	}

	if er == nil || er.Raised || len(er.Errors) > 0 || er.Root == nil {
		return
	}

	// A matrix the entry stage reported as TOOL instead of validating (value
	// aliases) is not a value the normaliser can expand: stop, incomplete.
	if slices.ContainsFunc(er.Tools, func(d diag.Diagnostic) bool { return d.Feature == "keyword.parallel" }) {
		return
	}

	// Stage 7: Config::Normalizer, on Config#jobs. GitLab raises its errors,
	// joined, before the logical checks.
	jobsEntry := er.Root.Child("jobs")
	if jobsEntry == nil {
		return
	}
	jobs := jobsEntry.Value()
	var nr *normalize.Result
	if !r.guard(prov.StageNormalized, func() { nr = normalize.Run(jobs, r.prof) }) {
		return
	}
	msg, ok := nr.Message()
	at := nr.Raised
	if at == nil && !ok {
		at = nr.Errors[0].At
	}
	if at != nil {
		sp := at.Span()
		res.Diags.Add(diag.Crash(diag.YAMLBinaryJoin, prov.StageNormalized, jobsEntry.Path(), &sp, "Encoding::CompatibilityError",
			"a job name or need of parallel:matrix, or the error about one, joins a non-ASCII !!binary string and other non-ASCII text"))
		return
	}
	res.Normalized = nr
	if len(nr.Errors) > 0 {
		seen := map[[2]string]bool{}
		for _, e := range nr.Errors {
			sp := e.At.Span()
			// The jobs of one expansion share the expression: one diagnostic
			// per message and place.
			id := [2]string{e.Message.String(), sp.String()}
			if seen[id] {
				continue
			}
			seen[id] = true
			// The first carries GitLab's joined error; the List keeps the
			// others in the extended view.
			gl := e.Message
			if len(seen) == 1 {
				gl = msg
			}
			res.Diags.Add(diag.New(diag.NRMMatrixVariable, jobsEntry.Path().Key(e.Job).Key("needs"), &sp).WithMessage(e.Message.String()).WithGitLab(gl.String()))
		}
		return
	}
	if c := comp; c != nil {
		b := tree.NewMapBuilder(2)
		for k, v := range c.Map().All() {
			switch s, _ := k.Sym(); s {
			case "stages":
				b.Set(k, v)
			case "jobs":
				b.Set(k, nr.Jobs)
			}
		}
		r.keep(prov.StageNormalized, b.Node(tree.Meta{Deriv: c.Derivation()}))
	}
	if r.stopAfter(prov.StageNormalized) {
		return
	}

	// Stage 8: the logical checks, on the normalised jobs.
	if !r.guard(prov.StageLogic, func() { res.Diags.AddAll(logic.Validate(er, nr.Jobs, nr.Shared)...) }) {
		return
	}
	if r.opts.Stop != prov.StageNone || res.Diags.HasFatal() || nr.Jobs == nil {
		return
	}
	// Result#builds of a valid result, after the logical checks.
	r.guard(prov.StageLogic, func() {
		var ds []diag.Diagnostic
		res.Builds, ds = buildJobs(valueOf(er.Root.Child("stages")), nr.Jobs, jobsEntry.Path())
		res.Diags.AddAll(ds...)
	})
}

// valueOf is the entry's value, nil for no entry.
func valueOf(e *entry.Node) *tree.Node {
	if e == nil {
		return nil
	}
	return e.Value()
}

// Failed is Result.Failed during the run.
func (r *run) Failed() bool { return r.res.Failed() }

// loadEntry is a run stopped after stage 1: the entry document alone, read and
// loaded, without expanding its includes. Its load error is GitLab's root-file
// message, unprefixed, whatever the mode.
func (r *run) loadEntry() {
	res := r.res
	path, err := source.LocalPath(r.opts.Entry)
	if err == nil {
		var f *source.Fetched
		if f, err = source.Local(r.ctx, r.opts.Resolver, path); err == nil {
			doc := res.Registry.Register(source.NewDocument(source.KindRoot, f))
			n, ds := interp.LoadFile(doc, r.prof)
			res.Diags.AddAll(ds...)
			if n != nil {
				r.keep(prov.StageLoaded, n)
			}
			return
		}
	}
	code, ok := source.CodeOf(err)
	if !ok {
		res.Diags.Add(diag.Internal(prov.StageLoaded, err))
		r.internal = true
		return
	}
	res.Diags.Add(diag.New(code, prov.Path{}, nil).WithStage(prov.StageLoaded).WithMessagef("%s: %v", r.opts.Entry, err))
}
