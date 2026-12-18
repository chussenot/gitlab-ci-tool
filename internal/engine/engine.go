// Upstream: lib/gitlab/ci/config.rb
// Upstream: lib/gitlab/ci/yaml_processor.rb

package engine

import (
	"context"
	"fmt"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/edgestages"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/extends"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/logic"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/reference"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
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
	// StageExtended, StageReferenced, StageMerged, StageComposed (the entry
	// stage) or StageLogic. StageNone runs every stage (up to StageLogic in
	// this slice; stage 7 needs no run, see doc.go).
	Stop prov.Stage
	// Instance is the identity written into include metadata; the zero value
	// means include.CompatInstance.
	Instance include.Instance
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
	// referenced, merged, composed (keyword.Composed: stages, variables,
	// workflow, jobs).
	Snapshots []Snapshot
	// Registry holds every document read, indexed by DocID.
	Registry *source.Registry
	// Graph is the include graph; nil when Stop is StageLoaded.
	Graph *include.Graph
	// Diags holds every diagnostic in GitLab's evaluation order, with the
	// GitLab-view and certainty marks applied.
	Diags *diag.List
	// Entry is the entry stage's result (stage 6); nil when it did not run.
	Entry *entry.Result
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
// GitLab view (Diags.Fatal), or the entry stage raised (an InheritError). The
// configuration then has that one error and no merged value, stages, jobs or
// include metadata.
func (r *Result) Failed() bool {
	if r.Entry != nil && r.Entry.Raised {
		return true
	}
	d, ok := r.Diags.Fatal()
	return ok && d.Stage <= prov.StageMerged
}

// Merged returns GitLab's merged configuration (Config#to_hash, the source of
// merged_yaml): the merged snapshot when stages 1–5 ran and none failed, with
// the in-place rewrites of stage 6 when it ran and reported no error; nil
// when the run failed or stopped earlier.
func (r *Result) Merged() *tree.Node {
	if r.Failed() {
		return nil
	}
	if r.gitlabMerged != nil {
		return r.gitlabMerged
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
	r := &run{ctx: ctx, opts: opts, prof: prof, res: &Result{Registry: &source.Registry{}, Diags: &diag.List{}}}
	r.stages()
	res := r.res
	res.Complete = !r.internal && !res.Diags.Incomplete() && res.Complete
	res.ExitCode = res.Diags.ExitCode(res.Complete)
	return res
}

// stopAfter reports whether the run ends after stage s.
func (r *run) stopAfter(s prov.Stage) bool {
	return (r.opts.Stop != prov.StageNone && s >= r.opts.Stop) || r.ctx.Err() != nil
}

// guard runs f as stage s, turning a panic into a TOOL002 diagnostic. It
// reports whether f returned normally.
func (r *run) guard(s prov.Stage, f func()) (ok bool) {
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
	loader := include.LoaderFunc(func(doc *source.Document) (*tree.Node, []diag.Diagnostic) {
		n, ds := yamlx.LoadFile(doc, r.prof)
		if _, seen := loaded[doc.ID]; !seen {
			loaded[doc.ID] = n
		}
		return n, ds
	})
	if !r.guard(prov.StageIncluded, func() {
		inc := include.Process(r.ctx, include.Options{
			Entry: r.opts.Entry, Mode: r.opts.Mode, Resolver: r.opts.Resolver, Loader: loader,
			Profile: r.prof, Registry: res.Registry, Diags: res.Diags, Instance: r.opts.Instance,
		})
		res.Graph = inc.Graph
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

	// Stage 6: the entries. Its derivations are StageComposed, so the
	// rewritten merged is not a snapshot of the merged stage.
	var er *entry.Result
	if !r.guard(prov.StageComposed, func() {
		er = entry.Run(keyword.Root, root, entry.Options{Profile: r.prof})
		res.Entry = er
		// Errors, warnings, then TOOL: List.Add marks what follows a TOOL
		// uncertain, and the entry result has marked its own.
		res.Diags.AddAll(er.Diagnostics()...)
		res.gitlabMerged = keyword.InPlace(root, er)
	}) {
		return
	}
	if c := keyword.Composed(er); c != nil {
		r.keep(prov.StageComposed, c)
	}
	if r.stopAfter(prov.StageComposed) {
		return
	}

	// Stage 7 (Config::Normalizer) leaves the jobs unchanged without
	// `parallel`, which the entry stage reports as TOOL. Stage 8: the logical
	// checks; nil when the entry stage raised or has an error.
	r.guard(prov.StageLogic, func() { res.Diags.AddAll(logic.Validate(er)...) })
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
			n, ds := yamlx.LoadFile(doc, r.prof)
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
