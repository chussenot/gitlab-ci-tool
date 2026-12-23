// Upstream: lib/gitlab/ci/config.rb:216-254
// Upstream: lib/gitlab/ci/project_config/source.rb:59-73
// Upstream: lib/gitlab/ci/project_config/project_setting.rb:9-28
// Upstream: lib/gitlab/ci/yaml_processor.rb:22-22

package include

import (
	"context"
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/interp"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// DefaultEntry is the configuration path GitLab uses when the project sets
// none (Project#ci_config_path_or_default).
const DefaultEntry = ".gitlab-ci.yml"

// Mode selects which GitLab entry point is reproduced.
type Mode uint8

const (
	// ModePipeline reproduces pipeline creation: Gitlab::Ci::ProjectConfig
	// wraps the entry file in a synthetic `include: [{local: <entry>}]`, so
	// the entry is processed as an include (its errors carry its location,
	// an empty file is "Local file … is empty!") that is not counted towards
	// ci_max_includes nor listed in the include metadata. It is the default.
	ModePipeline Mode = iota
	// ModeLint reproduces the static CI Lint (REST API, web page): the entry
	// file's content is processed as the root, without a wrapper.
	ModeLint
)

// String returns "pipeline" or "lint".
func (m Mode) String() string {
	switch m {
	case ModePipeline:
		return "pipeline"
	case ModeLint:
		return "lint"
	}
	return fmt.Sprintf("mode(%d)", uint8(m))
}

// ParseMode returns the mode named s ("pipeline" or "lint"); "" is pipeline.
func ParseMode(s string) (Mode, error) {
	switch s {
	case "", "pipeline":
		return ModePipeline, nil
	case "lint":
		return ModeLint, nil
	}
	return 0, fmt.Errorf("include: unknown mode %q (want lint or pipeline)", s)
}

// Loader turns one fetched document into its value tree: stage 1, which runs
// per document inside the include stage, as in GitLab (File::Base#content_result
// calls Yaml::Loader for each file). It is an interface so that the include
// stage does not depend on the YAML layer's implementation.
//
// Load returns the document's content root with String keys symbolised, as
// GitLab's loader returns it, and the diagnostics of loading. Positions in the
// tree refer to doc.ID. The contract:
//
//   - A load failure is reported as at least one diagnostic of severity error;
//     the first one carries GitLab's message unprefixed ("(<unknown>): …",
//     "Invalid configuration format"). The include stage adds the "`<location>`: "
//     prefix GitLab adds for included files. The root may then be nil.
//   - Content GitLab treats as no configuration (an empty stream, comments
//     only, blank documents) is a nil root or a blank one (null, false, "",
//     [] or {}) without an error.
//   - Any other content that is not a mapping is a load failure
//     (diag.YAMLInvalidFormat); the include stage reports it itself when a
//     loader does not.
//   - Diagnostics of other severities (duplicate keys, ignored documents) are
//     recorded as they are.
type Loader interface {
	Load(doc *source.Document) (*tree.Node, []diag.Diagnostic)
}

// LoaderFunc adapts a function to Loader.
type LoaderFunc func(doc *source.Document) (*tree.Node, []diag.Diagnostic)

// Load calls f.
func (f LoaderFunc) Load(doc *source.Document) (*tree.Node, []diag.Diagnostic) { return f(doc) }

// ArgsLoader is a Loader that also takes what GitLab gives the loader of an
// included file (File::Base#content_result): the include's inputs and the
// resolver of the file's spec:include in its own context. With a Loader that
// is not one, an include with inputs is skipped as unsupported.
type ArgsLoader interface {
	Loader
	LoadArgs(doc *source.Document, args interp.Args) (*tree.Node, []diag.Diagnostic)
}

// ArgsLoaderFunc adapts a function to ArgsLoader; Load passes zero Args.
type ArgsLoaderFunc func(doc *source.Document, args interp.Args) (*tree.Node, []diag.Diagnostic)

// Load calls f with zero Args.
func (f ArgsLoaderFunc) Load(doc *source.Document) (*tree.Node, []diag.Diagnostic) {
	return f(doc, interp.Args{})
}

// LoadArgs calls f.
func (f ArgsLoaderFunc) LoadArgs(doc *source.Document, args interp.Args) (*tree.Node, []diag.Diagnostic) {
	return f(doc, args)
}

// Options configures one run of the include stage.
type Options struct {
	// Entry is the configuration file, relative to the repository root;
	// "" means DefaultEntry.
	Entry string
	// Mode selects lint or pipeline behaviour; the zero value is pipeline.
	Mode Mode
	// Resolver fetches the entry file and every include. Required.
	Resolver source.Resolver
	// External serves what lies outside the repository: the files of
	// project, remote and component includes, and the files and trees of the
	// project a project or component file was read from. The include stage
	// never uses the network: a failure outcome is GitLab's error, a Get
	// error (*lock.Error) is its SRC diagnostic and the include is not
	// followed. Nil means a lockfile without entries.
	External lock.Source
	// Loader loads each fetched document. Required.
	Loader Loader
	// Profile holds ci_max_includes and ci_max_total_yaml_size_bytes. A zero
	// Profile (MaxIncludes 0) means gitlabversion.DefaultProfile().
	Profile gitlabversion.Profile
	// Registry receives every fetched document, in load order. Nil means a
	// new one, available in Result.Graph.Docs.
	Registry *source.Registry
	// Diags receives the diagnostics, in GitLab's evaluation order. Nil means
	// a new list, returned in Result.Diags.
	Diags *diag.List
	// Instance is the identity written into include metadata. The zero value
	// means CompatInstance.
	Instance Instance
	// Variables are the configuration variables (GitLab's config_variables,
	// from the --context file), lowest precedence first: what include
	// locations and include:rules read. YAML variables: never are.
	Variables vars.Collection
	// Facts are the context beyond Variables: what is unknown, the diffs and
	// the repository's files. Nil means evalctx.New(): no pipeline and no
	// diff. Lint mode reads them without the pipeline and changed paths.
	Facts *evalctx.Context
	// Inputs are the pipeline inputs: in ModePipeline the inputs of the
	// synthetic wrapper include, so the entry's header receives them; nil
	// for none. ModeLint ignores them, as the CI Lint passes none.
	Inputs *tree.Node
}

// Result is the outcome of the include stage.
type Result struct {
	// Root is the merged configuration without include: (snapshot
	// `included`). When an include failed, Root is still built, without the
	// failing includes, so that later stages can report extended
	// diagnostics; Failed says GitLab would have stopped. Root is nil only
	// when there is nothing to merge: the entry file could not be loaded, or
	// processing stopped at the include or fetch time limit, or at a crash.
	Root *tree.Node
	// Graph holds the documents and the include edges.
	Graph *Graph
	// Diags is the diagnostics list (Options.Diags, or a new one).
	Diags *diag.List
	// Failed reports that the stage recorded an error of the GitLab view:
	// GitLab would have stopped with it.
	Failed bool
	// Complete is false when an unsupported include form or an unreadable
	// file was met: the result may differ from GitLab's.
	Complete bool
	// FullyFilteredByRules is Context#any_includes_fully_filtered_by_rules?:
	// include:rules dropped every location of some non-empty include list.
	FullyFilteredByRules bool
}

// Process runs the include stage on the entry file: it loads it, expands its
// includes recursively exactly as GitLab's External::Processor does, and
// merges the result.
func Process(ctx context.Context, opts Options) *Result {
	if opts.Resolver == nil || opts.Loader == nil {
		panic("include: Options.Resolver and Options.Loader are required")
	}
	if opts.Entry == "" {
		opts.Entry = DefaultEntry
	}
	if opts.Profile.MaxIncludes == 0 && opts.Profile.MaxTotalYAMLSizeBytes == 0 {
		opts.Profile = gitlabversion.DefaultProfile()
	}
	if opts.Instance == (Instance{}) {
		opts.Instance = CompatInstance
	}
	if opts.Registry == nil {
		opts.Registry = &source.Registry{}
	}
	if opts.External == nil {
		opts.External = lock.NewReader("", nil, false)
	}
	if opts.Diags == nil {
		opts.Diags = &diag.List{Lint: opts.Mode == ModeLint}
	}
	facts := evalctx.New()
	if opts.Facts != nil {
		facts = *opts.Facts
	}
	if opts.Mode == ModeLint {
		facts = facts.WithoutPipeline()
	}
	opts.Facts = &facts
	p := &processor{
		ctx:       ctx,
		opts:      opts,
		graph:     &Graph{Instance: opts.Instance},
		edgeOfDoc: map[prov.DocID]int{},
		reported:  map[string]bool{},
	}
	var root *tree.Node
	switch opts.Mode {
	case ModeLint:
		root = p.lintRoot()
	default:
		root = p.pipelineRoot()
	}
	if p.aborted {
		root = nil
	}
	if len(p.unset) > 0 {
		p.add(diag.New(diag.LINTUnsetVariables, prov.Path{}, nil).WithStage(prov.StageIncluded).
			WithMessagef("variables read but not set in the context, so unset as GitLab would see them without it: %s", strings.Join(p.unset, ", ")))
	}
	p.graph.Docs = opts.Registry.Docs()
	return &Result{
		Root:     root,
		Graph:    p.graph,
		Diags:    opts.Diags,
		Failed:   p.failed,
		Complete: !p.incomplete,

		FullyFilteredByRules: p.filtered,
	}
}

// lintRoot processes the entry file's raw content as the root, as
// Gitlab::Ci::Lint and YamlProcessor do.
func (p *processor) lintRoot() *tree.Node {
	entry := p.opts.Entry
	fetched, err := source.Local(p.ctx, p.opts.Resolver, entry)
	if err != nil {
		// CI Lint is given content; a missing entry is the caller's problem,
		// not a GitLab message.
		code, ok := source.CodeOf(err)
		if !ok {
			code = diag.SRCRead
		}
		p.add(diag.New(code, prov.Path{}, nil).WithMessagef("entry file %s: %v", entry, err))
		return nil
	}
	if source.Blank(fetched.Bytes) {
		// YamlProcessor#initialize checks the raw content first, with a
		// fixed file name whatever the entry path.
		p.add(diag.New(diag.SRCEmpty, prov.Path{}, nil).
			WithGitLab("Please provide content of .gitlab-ci.yml").
			WithMessagef("entry file %s is empty", entry))
		return nil
	}
	doc := p.opts.Registry.Register(source.NewDocument(source.KindRoot, fetched))
	p.graph.Root, p.graph.HasRoot = doc.ID, true
	lvl := &level{doc: doc.ID, edge: -1, chain: []link{{location: entry, real: entry, doc: doc.ID}}, vars: p.opts.Variables}
	var node *tree.Node
	var ds []diag.Diagnostic
	if al, ok := p.opts.Loader.(ArgsLoader); ok {
		node, ds = al.LoadArgs(doc, p.args(nil, lvl, lvl))
		if p.aborted {
			return nil
		}
	} else {
		node, ds = p.opts.Loader.Load(doc)
	}
	var failed bool
	for _, d := range ds {
		if d.IsError() {
			failed = true
		}
		p.add(d)
	}
	if failed {
		return nil
	}
	switch {
	case node != nil && node.Kind() == tree.KindMap && node.Len() == 0:
		// Already the empty Hash: kept, with its own provenance.
	case rubyBlank(node):
		// Yaml::Result#content: `@config.first || {}`.
		start := prov.PointSpan(prov.Pos{Doc: doc.ID, Line: 1, Col: 1})
		node = tree.NewMap(nil, tree.Meta{Span: start, Deriv: prov.Parse(start, prov.ParseDetail{Tag: "!!map"})})
	case node.Kind() != tree.KindMap:
		p.add(diag.New(diag.YAMLInvalidFormat, prov.Path{}, nil).WithGitLab("Invalid configuration format"))
		return nil
	}
	root := p.expand(node, lvl)
	if root != nil && lvl.merged {
		root = p.wrapRoot(root)
	}
	return root
}

// pipelineRoot processes the synthetic `include: [{local: <entry>}]` that
// Gitlab::Ci::ProjectConfig::ProjectSetting builds for pipeline creation. The
// wrapper's own content is {include: [...]}, merged after the entry's result
// and then deleted, so the root is the entry's expanded content without
// include:.
func (p *processor) pipelineRoot() *tree.Node {
	top := &level{internal: true, edge: -1, vars: p.opts.Variables}
	entry := removeLeadingSlashesString(p.opts.Entry)
	loc := &location{}
	if p.opts.Inputs != nil {
		loc.params = []param{{name: "inputs", sym: true, value: p.opts.Inputs}}
	}
	f := &file{
		loc:      loc,
		kind:     source.KindLocal,
		location: entry,
		shown:    vars.Mask(entry, p.opts.Variables),
		edge:     -1,
		root:     true,
	}
	p.verify([]*file{f}, top)
	if p.aborted || f.status != EdgeLoaded {
		return nil
	}
	return p.wrapRoot(deleteInclude(f.result))
}
