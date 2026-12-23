// Upstream: lib/gitlab/ci/config/external/processor.rb
// Upstream: lib/gitlab/ci/config/external/mapper/verifier.rb
// Upstream: lib/gitlab/ci/config/external/file/base.rb
// Upstream: lib/gitlab/ci/config/external/file/local.rb
// Upstream: lib/gitlab/ci/config/external/file/template.rb
// Upstream: lib/gitlab/ci/config/external/context.rb:108-122
// Upstream: lib/gitlab/ci/pipeline/chain/config/process.rb:33-40

package include

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/interp"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// processor holds the state GitLab shares across one include tree through
// Context#mutate: the expandset (here the graph's edges), the limits, and the
// diagnostics.
type processor struct {
	ctx   context.Context
	opts  Options
	graph *Graph
	// edgeOfDoc maps every included document to the edge that loaded it.
	edgeOfDoc map[prov.DocID]int
	// aborted is set when GitLab stops the whole tree at once (the include
	// limit, the fetch time limit, a crash): nothing more is fetched, merged
	// or reported.
	aborted bool
	// refused counts the remote URLs GitLab's HTTP client refused for their
	// scheme; timedOut is the error once their waits pass the fetch limit.
	refused  int
	timedOut *diag.Diagnostic
	// failed: a GitLab-view error was recorded. incomplete: an unsupported
	// or unreadable point was recorded.
	failed, incomplete bool
	// filtered: include:rules dropped a whole non-empty list.
	filtered bool
	// reported dedupes the extended-view LINT006/LINT007 findings.
	reported map[string]bool
	// counted is the expandset's size: the edges but the skipped ones.
	counted int
	// loadUnknown is a variable of unknown value expand_vars read in the
	// file being loaded, "" for none.
	loadUnknown string
	// inputsAt is the header that declares inputs the context does not give.
	inputsAt *prov.Span
	// unset lists, once each in first-read order, the variables read but
	// not set.
	unset []string
	// lockItems are the entries of each lockfile text read for its positions,
	// by the text's first byte (lockEntries).
	lockItems map[*byte][]*tree.Node
}

// level is the Context of one include list: the file whose include: is being
// expanded.
type level struct {
	// doc is the including document; edge the edge that loaded it (-1 for the
	// entry document).
	doc  prov.DocID
	edge int
	// internal is the top-level context of pipeline mode, whose single file
	// (the entry) is not counted (Context#internal_include?).
	internal bool
	// chain lists the files from the entry down to this one.
	chain []link
	// total is total_file_size_in_bytes, which Context#mutate does not carry
	// over: the size limit applies per include list.
	total        int64
	sizeReported bool
	// merged is set once at least one file was merged into this level.
	merged bool
	// parent is the location of the local file whose include: this is
	// (Context#parent_file); hasParent is false for the entry content of
	// lint mode and the top level of pipeline mode.
	parent    string
	hasParent bool
	// noProject is set for the includes of a template or remote file:
	// Context#mutate drops the project there, so a local include has no
	// repository to read and a component include is refused.
	noProject bool
	// project and sha are, for the includes of a project or component file
	// (and of its local includes), that project's full path and commit:
	// their local files and listings come from the lock. "" for the
	// analysed project.
	project, sha string
	// component is the component data of a component file and its local
	// includes (Context#component_data), nil elsewhere.
	component func() *tree.Node
	// vars are the context's variables: the run's at the top and in local,
	// project and component files, none in a template or remote file (whose
	// expand_context_attrs pass none to mutate).
	vars vars.Collection
}

// link is one step of an include chain.
type link struct {
	// location is the file as displayed; real is its identity (the
	// resolved location), which only comparisons read.
	location, real string
	doc            prov.DocID
	entry          prov.Span
	path           prov.Path
}

// file is one File::Local (or another File class) of an include list.
type file struct {
	loc  *location
	kind source.Kind
	// location is the location as GitLab prints it (local: leading slashes
	// removed), before masking; shown is it masked (masked_location), as
	// every message and the metadata show it.
	location, shown string
	// index is the file's position in its list; edge its index in
	// graph.Edges, -1 for the pipeline wrapper's entry file.
	index, edge int
	// root marks the entry file processed through the pipeline wrapper.
	root bool
	// inputsOnly marks a file of a header's spec:include (inputs_only!): it
	// is not include-expanded and holds only inputs.
	inputsOnly bool
	// errs are the errors GitLab collects on the file and raises, first one
	// first, once the whole list has been verified.
	errs   []diag.Diagnostic
	status EdgeStatus
	result *tree.Node
}

func (f *file) valid() bool { return len(f.errs) == 0 && f.status != EdgeUnsupported }

// add records d and keeps the stage's verdicts.
func (p *processor) add(d diag.Diagnostic) diag.Diagnostic {
	if d.Stage == prov.StageNone {
		if info, ok := diag.Lookup(d.Code); ok && info.Stage == prov.StageNone {
			d = d.WithStage(prov.StageIncluded)
		}
	}
	rec := p.opts.Diags.Add(d)
	if rec.Reported && rec.IsError() {
		p.failed = true
	}
	if info, ok := diag.Lookup(rec.Code); ok && info.Incomplete {
		p.incomplete = true
	}
	return rec
}

// unsupported records a TOOL001 diagnostic for an include entry.
func (p *processor) unsupported(feature string, l *location, msg string) {
	d := diag.Unsupported(feature, prov.StageIncluded, l.path, spanPtr(l.span))
	if msg != "" {
		d = d.WithMessage(msg)
	}
	p.add(d)
}

// entryDiag starts a diagnostic about an include entry of the list at lvl.
func (p *processor) entryDiag(code diag.Code, l *location, lvl *level) diag.Diagnostic {
	return diag.New(code, l.path, spanPtr(l.span)).WithRelated(chainRelated(lvl.chain)...)
}

// fileDiag is a diagnostic about file f of the list at lvl, with GitLab's
// message gitlab and the include chain in the extended view. A message about a
// non-ASCII !!binary location is binary too, and GitLab raises on it when a
// masked variable has a non-ASCII value (MaskSecret.mask!): it is then the
// crash, and d is left to the extended view.
func (p *processor) fileDiag(code diag.Code, f *file, lvl *level, gitlab, msg string) diag.Diagnostic {
	location := tree.TextOf(f.loc.get(f.kind.String()), false)
	if strings.Contains(gitlab, f.shown) && slices.ContainsFunc(lvl.vars, func(v vars.Variable) bool {
		return v.Masked && !rubyBlankString(v.Value) && joinRaises(location, v)
	}) {
		if !p.aborted {
			p.fileCrash(diag.YAMLBinaryJoin, f, lvl, "Encoding::CompatibilityError", "GitLab masks the non-ASCII value of a variable in a non-ASCII !!binary include location")
		}
		gitlab = ""
	}
	d := diag.New(code, f.loc.path, spanPtr(f.loc.span)).WithRelated(chainRelated(lvl.chain)...)
	if gitlab != "" {
		d = d.WithGitLab(gitlab)
		d.GitLabBinary = tree.TextIn(gitlab, location.IsBinary()).IsBinary()
	}
	return d.WithMessage(msg + chainSuffix(lvl.chain, f.shown))
}

// chainRelated lists the include entries that led to the list at the end of
// chain, outermost first.
func chainRelated(chain []link) []diag.Related {
	var out []diag.Related
	for i := 1; i < len(chain); i++ {
		if !chain[i].entry.IsValid() {
			continue
		}
		out = append(out, diag.Related{
			Label: "included from " + chain[i-1].location,
			Span:  chain[i].entry,
			Path:  chain[i].path,
		})
	}
	return out
}

// chainSuffix renders the include chain for the tool's own message:
// " (included from .gitlab-ci.yml → ci/a.yml)".
func chainSuffix(chain []link, loc string) string {
	if len(chain) == 0 {
		return ""
	}
	names := make([]string, 0, len(chain)+1)
	for _, l := range chain {
		names = append(names, l.location)
	}
	names = append(names, loc)
	return " (include chain: " + strings.Join(names, " → ") + ")"
}

func spanPtr(s prov.Span) *prov.Span {
	if !s.IsValid() {
		return nil
	}
	return &s
}

// expand is External::Processor#perform on a file's own content values: it
// runs the mapper and the verifier on values' include list, then merges
// {} ← each file in order ← values and deletes include. It returns values
// unchanged when the list resolves to no file, include: included.
func (p *processor) expand(values *tree.Node, lvl *level) *tree.Node {
	inc, _ := values.Get("include")
	items := includeItems(inc, prov.KeyPath("include"))
	if len(items) == 0 {
		return values
	}
	locs := p.normalize(items, lvl)
	locs = p.filter(locs, lvl)
	locs = p.expandLocations(locs, lvl)
	locs = p.expandVariables(locs, lvl)
	if p.aborted {
		return nil
	}
	files := p.match(locs, lvl)
	if len(files) == 0 {
		// Nothing resolved to a file (an unmatched wildcard, a project include
		// without file:): `return @values if @external_files.empty?`.
		return values
	}
	p.verify(files, lvl)
	if p.aborted {
		return nil
	}
	var content *tree.Node
	for _, f := range files {
		if f.status == EdgeLoaded {
			content = p.merge(content, f.result, f.edge)
			lvl.merged = true
		}
	}
	content = p.merge(content, values, lvl.edge)
	return deleteInclude(content)
}

// yamlExtension is File::Base::YAML_ALLOWLIST_EXTENSION, /.+\.(yml|yaml)$/i,
// with Ruby's $ (end of any line).
var yamlExtension = regexp.MustCompile(`(?im).+\.(?:yml|yaml)$`)

// rubyBasename is File.basename: the last component, trailing slashes
// ignored; "/" for a path of slashes only.
func rubyBasename(s string) string {
	t := strings.TrimRight(s, "/")
	if t == "" {
		if s == "" {
			return ""
		}
		return "/"
	}
	if i := strings.LastIndexByte(t, '/'); i >= 0 {
		return t[i+1:]
	}
	return t
}

// verify is the Verifier's three passes over one list, then the Processor's
// validate_external_files!: the first error of the first invalid file is what
// GitLab raises, so the files' collected errors are recorded in file order
// only after the passes, while the errors GitLab raises on the spot (the
// include limit, the size limit, and errors raised by nested lists) are
// recorded when they happen.
func (p *processor) verify(files []*file, lvl *level) {
	defer p.flush(files)

	// Pass 1: count, check the limit, validate the location.
	for _, f := range files {
		if !lvl.internal {
			f.edge = p.addEdge(f, lvl)
			if p.counted > p.opts.Profile.MaxIncludes {
				limit := p.opts.Profile.MaxIncludes
				p.add(p.fileDiag(diag.INCMaxIncludes, f, lvl,
					fmt.Sprintf("Maximum of %d nested includes are allowed!", limit),
					fmt.Sprintf("more than %d includes: %s is include number %d", limit, f.shown, p.counted)))
				p.aborted = true
				return
			}
		}
		p.validateLocation(f, lvl)
		if p.aborted {
			return
		}
	}

	// Pass 2 (context and content preloading): reading a template checks its
	// name, which raises past Config; nothing else is observable.
	for _, f := range files {
		if f.valid() && f.kind == source.KindTemplate {
			if _, _, err := source.FindTemplate(strings.TrimSuffix(f.location, source.TemplateSuffix)); err != nil {
				p.fileCrash(diag.INCTemplatePath, f, lvl, "its path check raises", fmt.Sprintf("%s: %v%s", f.shown, err, chainSuffix(lvl.chain, f.shown)))
				return
			}
		}
	}

	// Pass 3 fetches, loads, expands and measures each file.
	for _, f := range files {
		if p.aborted {
			return
		}
		if !f.valid() {
			continue
		}
		if f.kind == source.KindArtifact {
			// File::Artifact#validate_context!: the analysed pipeline is
			// never a child pipeline.
			f.errs = append(f.errs, p.fileDiag(diag.INCArtifact, f, lvl,
				"Including configs from artifacts is only allowed when triggering child pipelines",
				fmt.Sprintf("%s: artifact includes resolve only in a child pipeline, which is not analysed", f.shown)))
			continue
		}
		size, ok := p.loadFile(f, lvl)
		if p.aborted {
			return
		}
		if !ok {
			continue
		}
		lvl.total += rubyStringMemsize(size)
		if lvl.total > p.opts.Profile.MaxTotalYAMLSizeBytes && !lvl.sizeReported {
			lvl.sizeReported = true
			p.add(p.fileDiag(diag.INCTotalSize, f, lvl,
				"Total size of combined CI/CD configuration is too big",
				fmt.Sprintf("the files of this include list take about %d bytes, more than ci_max_total_yaml_size_bytes (%d)", lvl.total, p.opts.Profile.MaxTotalYAMLSizeBytes)))
		}
	}
}

// flush records the files' collected errors in file order: GitLab raises the
// first one (Processor#validate_external_files!); the others are the extended
// view.
func (p *processor) flush(files []*file) {
	for _, f := range files {
		for _, d := range f.errs {
			p.add(d)
		}
		if f.status == 0 {
			// Invalid, or never reached because processing stopped.
			f.status = EdgeFailed
		}
		p.setEdgeStatus(f)
	}
}

// addEdge appends f to the expandset and returns its index. It also records
// the extended-view findings GitLab does not report: an include cycle and a
// repeated include.
func (p *processor) addEdge(f *file, lvl *level) int {
	e := Edge{
		Parent:    lvl.doc,
		Entry:     f.loc.span,
		Path:      f.loc.path,
		Index:     f.index,
		Kind:      f.kind,
		Location:  f.shown,
		real:      f.location,
		Written:   f.loc.written(f.kind, lvl),
		Variables: f.loc.refs,
		Status:    EdgeFailed,
		Inputs:    f.loc.get("inputs"),
	}
	switch f.kind {
	case source.KindLocal:
		e.Extra = f.loc.view().extra()
	case source.KindProject:
		e.Extra = p.projectExtra(f, lvl)
	case source.KindTemplate, source.KindRemote, source.KindComponent:
		e.Extra = tree.NewMapBuilder(0).Freeze() // their metadata: extra: {}
	}
	switch {
	case lvl.noProject:
	case lvl.project != "":
		e.ContextProject, e.ContextSHA = lvl.project, lvl.sha
	default:
		e.ContextProject, e.ContextSHA = p.opts.Instance.ProjectPath, p.opts.Instance.SHA
	}
	if f.kind == source.KindLocal {
		cycle := false
		for _, l := range lvl.chain {
			if l.real == f.location {
				cycle = true
				break
			}
		}
		key := ""
		switch {
		case cycle:
			key = "cycle:" + lvl.chain[len(lvl.chain)-1].real + "\x00" + f.location
			if !p.reported[key] {
				p.reported[key] = true
				names := make([]string, 0, len(lvl.chain)+1)
				for _, l := range lvl.chain {
					names = append(names, l.location)
				}
				names = append(names, f.shown)
				p.add(diag.New(diag.LINTIncludeCycle, f.loc.path, spanPtr(f.loc.span)).
					WithStage(prov.StageIncluded).
					WithRelated(chainRelated(lvl.chain)...).
					WithMessagef("%s includes itself: %s; GitLab expands the cycle until the limit of %d includes", f.shown, strings.Join(names, " → "), p.opts.Profile.MaxIncludes))
			}
		case p.seen(f.location):
			key = "dup:" + f.location
			if !p.reported[key] {
				p.reported[key] = true
				p.add(diag.New(diag.LINTDuplicateInclude, f.loc.path, spanPtr(f.loc.span)).
					WithStage(prov.StageIncluded).
					WithRelated(chainRelated(lvl.chain)...).
					WithMessagef("%s is included more than once; GitLab merges it again each time and counts every inclusion", f.shown))
			}
		}
	}
	p.graph.Edges = append(p.graph.Edges, e)
	p.counted++
	return len(p.graph.Edges) - 1
}

// seen reports whether a local file at location (its identity, not its
// display) is already in the expandset.
func (p *processor) seen(location string) bool {
	n := 0
	for _, e := range p.graph.Edges {
		if e.Kind == source.KindLocal && e.Status != EdgeSkipped && e.real == location {
			n++
		}
	}
	return n > 0
}

func (p *processor) setEdgeStatus(f *file) {
	if f.edge >= 0 && f.status != 0 {
		p.graph.Edges[f.edge].Status = f.status
	}
}

// loadFile is pass 3 for one local file: validate_content_presence!,
// load_and_validate_expanded_hash! (which expands the file's own includes,
// recursively) and validate_parsed_content_presence!. It returns the
// content's size in bytes and whether the file is valid.
func (p *processor) loadFile(f *file, lvl *level) (int, bool) {
	var fetched *source.Fetched
	var ok bool
	switch f.kind {
	case source.KindTemplate:
		fetched, ok = p.fetchTemplate(f, lvl)
	case source.KindProject:
		fetched, ok = p.fetchProject(f, lvl)
	case source.KindRemote:
		fetched, ok = p.fetchRemote(f, lvl)
	case source.KindComponent:
		fetched, ok = p.fetchComponent(f, lvl)
	default:
		fetched, ok = p.fetchLocal(f, lvl)
	}
	if !ok {
		return 0, false
	}
	size := len(fetched.Bytes)
	if fetched.Raw != nil {
		size = len(fetched.Raw)
	}
	al, argsLoader := p.opts.Loader.(ArgsLoader)
	if f.loc.get("inputs") != nil && !argsLoader {
		f.status = EdgeUnsupported
		p.unsupported("include.inputs", f.loc, fmt.Sprintf("include:inputs is not supported by this loader: %s was skipped", f.shown))
		return 0, false
	}

	kind := f.kind
	if f.root {
		kind = source.KindRoot
	}
	doc := p.opts.Registry.Register(source.NewDocument(kind, fetched))
	if f.root {
		p.graph.Root, p.graph.HasRoot = doc.ID, true
	}
	if f.edge >= 0 {
		id := doc.ID
		p.graph.Edges[f.edge].Child = &id
		p.edgeOfDoc[doc.ID] = f.edge
	}

	// The file's own context: its spec:include and its include: list
	// resolve in it (expanded_context).
	child := p.childLevel(f, lvl, fetched)
	child.doc, child.edge = doc.ID, f.edge
	child.chain = append(append(make([]link, 0, len(lvl.chain)+1), lvl.chain...),
		link{location: f.shown, real: f.location, doc: doc.ID, entry: f.loc.span, path: f.loc.path})

	var node *tree.Node
	var ds []diag.Diagnostic
	if argsLoader {
		// header_include_context: the file's own context, its includer's
		// with ci_spec_include_own_context off.
		hdrLvl := child
		if !p.opts.Profile.FeatureFlag("ci_spec_include_own_context") {
			hdrLvl = lvl
		}
		args := p.args(f.loc.get("inputs"), hdrLvl, lvl)
		args.Component = child.component
		if f.kind == source.KindComponent {
			args.ComponentAddress = f.shown
		}
		if f.root && p.opts.Facts.InputsNotKnown {
			args.InputsNotKnown = func(at *prov.Span) { p.inputsAt = at }
		}
		outer := p.loadUnknown
		p.loadUnknown = ""
		node, ds = al.LoadArgs(doc, args)
		if p.aborted { // the time limit passed in its spec:include
			return 0, false
		}
		unknown := p.loadUnknown
		p.loadUnknown = outer
		if p.inputsAt != nil {
			f.status = EdgeUnsupported
			p.missingFact(prov.KeyPath("spec", "inputs"), p.inputsAt, lvl, evalctx.NotKnownInputs, "", "the header of "+f.shown+" declares: it was not loaded")
			return 0, false
		}
		if unknown != "" {
			// expand_vars read it: the content and its errors rest on a
			// guess, so none is reported.
			f.status = EdgeUnsupported
			p.missingFact(f.loc.path, spanPtr(f.loc.span), lvl, unknown, "", "expand_vars reads in "+f.shown+": it was not merged")
			return 0, false
		}
	} else {
		node, ds = p.opts.Loader.Load(doc)
	}
	loadFailed := false
	for _, d := range ds {
		if !d.IsError() {
			p.add(d)
			continue
		}
		if d.Code.Info().Crash != "" {
			p.aborted = true
			p.add(d.WithRelated(chainRelated(lvl.chain)...))
			return 0, false
		}
		loadFailed = true
		if d.GitLab != "" && d.Code != diag.INCComponentSpecInclude {
			// File::Base#load_and_validate_expanded_hash!: "`location`: error";
			// File::Component's own check runs before it and has no prefix.
			if _, ok := tree.Join([]tree.RubyString{tree.Text(f.shown), tree.TextIn(d.GitLab, d.GitLabBinary)}, ""); !ok {
				what := fmt.Sprintf("the error of %s joins this location and a non-ASCII !!binary string", f.shown)
				if !d.Certain {
					f.status = EdgeUnsupported
					p.unsupported(diag.YAMLBinaryJoin.Info().Crash, f.loc, what)
					return 0, false
				}
				p.fileCrash(diag.YAMLBinaryJoin, f, lvl, "Encoding::CompatibilityError", what)
				return 0, false
			}
			d = d.WithGitLab(fmt.Sprintf("`%s`: %s", f.shown, d.GitLab))
		}
		d = d.WithRelated(chainRelated(lvl.chain)...)
		f.errs = append(f.errs, d)
	}
	if loadFailed {
		return 0, false
	}
	if rubyBlank(node) {
		f.errs = append(f.errs, p.fileDiag(diag.INCNoConfiguration, f, lvl,
			fmt.Sprintf("Included file `%s` contains no configuration!", f.shown),
			fmt.Sprintf("%s has no configuration", f.shown)))
		return 0, false
	}
	if node.Kind() != tree.KindMap {
		f.errs = append(f.errs, p.fileDiag(diag.YAMLInvalidFormat, f, lvl,
			fmt.Sprintf("`%s`: Invalid configuration format", f.shown),
			fmt.Sprintf("%s is not a mapping", f.shown)))
		return 0, false
	}

	if f.inputsOnly {
		// validate_content_keys!; expand_includes returns the hash as is.
		if keys := unknownHeaderKeys(node, p.opts.Profile.RubyAtLeast("3.4")); keys != "" {
			f.errs = append(f.errs, p.fileDiag(diag.INPHeaderInclude, f, lvl,
				fmt.Sprintf("Header include file `%s` contains unknown keys: %s", f.shown, keys),
				fmt.Sprintf("%s is a spec:include file, which may hold only inputs: it also holds %s", f.shown, keys)))
			return 0, false
		}
		f.result = node
		f.status = EdgeLoaded
		return size, true
	}
	res := p.expand(node, child)
	if p.aborted {
		return 0, false
	}
	f.result = res
	f.status = EdgeLoaded
	return size, true
}

// args is what a file is loaded with: the include's inputs, its
// spec:include, resolved in lvl, and its yaml_context's variables, from's.
func (p *processor) args(inputs *tree.Node, lvl, from *level) interp.Args {
	return interp.Args{Inputs: inputs, Header: func(spec *tree.Node) interp.HeaderResult { return p.headerInclude(spec, lvl) },
		Variables: from.vars, Unset: func(name string) {
			if p.undetermined(from, name) {
				p.loadUnknown = name
				return
			}
			p.noteUnset(name)
		}}
}

// fetchLocal is validate_context!, validate_content_presence! and the read of
// an include:local file.
func (p *processor) fetchLocal(f *file, lvl *level) (*source.Fetched, bool) {
	if lvl.noProject {
		f.errs = append(f.errs, p.fileDiag(diag.INCNoProject, f, lvl,
			fmt.Sprintf("Local file `%s` does not have project!", f.shown),
			fmt.Sprintf("%s is included from a template or remote file, which has no project to read it from", f.shown)))
		return nil, false
	}
	if tree.TextOf(f.loc.get("local"), false).IsBinary() {
		// File::Local looks the blob up under its binary path, and the blobs
		// read are keyed by their UTF-8 one.
		f.errs = append(f.errs, p.fileDiag(diag.SRCNotFound, f, lvl,
			fmt.Sprintf("Local file `%s` does not exist!", f.shown),
			fmt.Sprintf("%s: a non-ASCII !!binary location never names a file", f.shown)))
		return nil, false
	}
	if lvl.project != "" {
		return p.fetchForeignLocal(f, lvl)
	}
	tainted := len(f.loc.maskedVars(lvl.vars)) > 0
	fetched, err := source.Local(p.ctx, p.opts.Resolver, f.location)
	if err != nil {
		// The resolver's error names the real path: for a location built from
		// a masked variable only its class is shown.
		msg := err.Error()
		if tainted {
			msg = errorClass(err)
		}
		switch {
		case errors.Is(err, source.ErrRead):
			f.errs = append(f.errs, p.fileDiag(diag.SRCRead, f, lvl, "", fmt.Sprintf("%s could not be read: %s", f.shown, msg)))
		case errors.Is(err, source.ErrUnsupported):
			f.status = EdgeUnsupported
			p.unsupported("include.local", f.loc, fmt.Sprintf("the source cannot serve %s", f.shown))
		default:
			code, ok := source.CodeOf(err)
			if !ok {
				code = diag.SRCNotFound
			}
			f.errs = append(f.errs, p.fileDiag(code, f, lvl,
				fmt.Sprintf("Local file `%s` does not exist!", f.shown),
				fmt.Sprintf("%s: %s", f.shown, msg)))
		}
		return nil, false
	}
	// The document is named as GitLab's metadata names it (masked_location),
	// its display path derived from that name when a masked value went in.
	if tainted {
		prefix, ok := strings.CutSuffix(fetched.Display, fetched.Location)
		if !ok {
			prefix = ""
		}
		fetched.Display = prefix + f.shown
	}
	fetched.Location = f.shown
	if source.Blank(fetched.Bytes) {
		f.errs = append(f.errs, p.fileDiag(diag.SRCEmpty, f, lvl,
			fmt.Sprintf("Local file `%s` is empty!", f.shown),
			fmt.Sprintf("%s is empty", f.shown)))
		return nil, false
	}
	if fetched.Symlink {
		p.add(diag.New(diag.LINTSymlink, f.loc.path, spanPtr(f.loc.span)).
			WithStage(prov.StageIncluded).
			WithMessagef("%s is a symbolic link: GitLab reads the link's target path (%q) as its content", f.shown, string(fetched.Bytes)))
	}
	return fetched, true
}

// errorClass is the failure class of a source error, without its detail.
func errorClass(err error) string {
	for _, c := range []error{source.ErrNotFound, source.ErrEscapesRoot, source.ErrNotRegular, source.ErrRead, source.ErrNotCanonical, source.ErrUnsupported} {
		if errors.Is(err, c) {
			return c.Error()
		}
	}
	return "could not be read"
}

// crash records that GitLab raises rubyError, which nothing rescues, on the
// include entry l, and stops the whole tree.
func (p *processor) crash(code diag.Code, l *location, lvl *level, rubyError, what string) {
	p.aborted = true
	p.add(diag.Crash(code, prov.StageIncluded, l.path, spanPtr(l.span), rubyError, what).WithRelated(chainRelated(lvl.chain)...))
}

// fileCrash is crash on the file f.
func (p *processor) fileCrash(code diag.Code, f *file, lvl *level, rubyError, what string) {
	if p.opts.Mode == ModeLint {
		f.status = EdgeUnsupported
	}
	p.crash(code, f.loc, lvl, rubyError, what)
}

// fetchTemplate reads an include:template file from the vendored bundle
// (File::Template#content, validate_content_presence!); pass 2 has checked
// its name.
func (p *processor) fetchTemplate(f *file, lvl *level) (*source.Fetched, bool) {
	// lock records every template read, so one named by a masked variable
	// would put the value (or the template it names) in the lockfile.
	if p.maskedRefused(f, lvl, lock.Template(f.location)) {
		return nil, false
	}
	content, ok, _ := source.FindTemplate(strings.TrimSuffix(f.location, source.TemplateSuffix))
	if !ok || source.Blank(content) {
		f.errs = append(f.errs, p.fileDiag(diag.SRCNotFound, f, lvl,
			fmt.Sprintf("Included file `%s` is empty or does not exist!", f.shown),
			fmt.Sprintf("no template named %s in the bundle of GitLab %s", f.shown, source.TemplateBundleCommit[:8])))
		return nil, false
	}
	return &source.Fetched{Location: f.location, Display: "template:" + f.location, Bytes: content}, true
}
