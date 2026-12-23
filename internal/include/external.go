// Upstream: lib/gitlab/ci/config/external/file/base.rb:93-99
// Upstream: lib/gitlab/ci/config/external/file/project.rb
// Upstream: lib/gitlab/ci/config/external/file/remote.rb:20-58
// Upstream: lib/gitlab/ci/config/external/file/remote.rb:160-166
// Upstream: lib/gitlab/ci/config/external/file/remote.rb:236-246
// Upstream: lib/gitlab/ci/config/external/context.rb:128-130
// Upstream: lib/gitlab/patch/uri.rb:7-11
// Upstream: lib/gitlab/ci/config/external/file/component.rb
// Upstream: lib/gitlab/ci/components/instance_path.rb:12-14
// Upstream: lib/gitlab/ci/config/external/file/artifact.rb:46-58

package include

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// validateLocation is File::<Type>#validate_location!, the Verifier's first
// pass: Base's (a String location, then its YAML extension) for every type
// but component, which checks the type only; template's suffix and remote's
// URL after it. local: and project: locations are Strings already
// (remove_leading_slashes calls to_s).
func (p *processor) validateLocation(f *file, lvl *level) {
	if feature, msg := p.unreproducible(f); msg != "" {
		f.status = EdgeUnsupported
		p.unsupported(feature, f.loc, msg)
		return
	}
	_, isString := rubyString(f.loc.get(f.kind.String()))
	if f.kind == source.KindLocal || f.kind == source.KindProject {
		isString = true
	}
	notString := func() {
		f.errs = append(f.errs, p.fileDiag(diag.INCLocationNotString, f, lvl,
			fmt.Sprintf("Included file `%s` needs to be a string", f.shown),
			fmt.Sprintf("the %s location %s is not a string", f.kind, f.shown)))
	}
	if isString && f.kind != source.KindComponent && strings.Contains(f.location, "\x00") {
		// File.basename, in invalid_extension?.
		p.fileCrash(diag.INCNullByte, f, lvl, "ArgumentError", fmt.Sprintf("an `include:%s` location that holds a null byte", f.kind))
		return
	}
	switch {
	case f.kind == source.KindComponent:
		if !isString {
			notString()
		}
		return
	case !isString:
		notString()
	case !yamlExtension.MatchString(rubyBasename(f.location)):
		f.errs = append(f.errs, p.fileDiag(diag.INCNotYAMLExtension, f, lvl,
			fmt.Sprintf("Included file `%s` does not have YAML extension!", f.shown),
			fmt.Sprintf("%s does not end in .yml or .yaml", f.shown)))
	}
	switch {
	case f.kind == source.KindTemplate && !strings.HasSuffix(f.location, source.TemplateSuffix):
		f.errs = append(f.errs, p.fileDiag(diag.INCTemplateLocation, f, lvl,
			fmt.Sprintf("Template file `%s` is not a valid location!", f.shown),
			fmt.Sprintf("%s does not end in %s", f.shown, source.TemplateSuffix)))
	case f.kind == source.KindRemote && (!isString || !validURL(tree.TextOf(f.loc.get("remote"), false))):
		f.errs = append(f.errs, p.fileDiag(diag.INCRemoteAddress, f, lvl,
			fmt.Sprintf("Remote file `%s` does not have a valid address!", f.shown),
			fmt.Sprintf("%s is not a valid http or https URL", f.shown)))
	}
}

// unreproducible says why GitLab's answer for the location of f cannot be
// told, "" when it can.
func (p *processor) unreproducible(f *file) (feature, msg string) {
	feature = "include." + f.kind.String()
	keys := []string{f.kind.String()}
	if f.kind == source.KindProject {
		keys = append(keys, "file", "ref")
	}
	for _, key := range keys {
		v := f.loc.get(key)
		if v == nil {
			continue
		}
		if _, ok := tree.Inspect(v, p.opts.Profile.RubyAtLeast("3.4")); !ok && v.Kind() != tree.KindRef {
			return feature, fmt.Sprintf("a list or a hash holding a !reference in `include:%s`: GitLab refuses it with a message that holds a Ruby object address", key)
		}
		switch f.kind {
		case source.KindProject, source.KindComponent:
			if tree.TextOf(v, false).IsBinary() {
				return feature, fmt.Sprintf("the `include:%s` %s is a non-ASCII !!binary string, which GitLab compares and sends as binary", key, f.shown)
			}
		}
	}
	return "", ""
}

// childLevel is the context f's own includes run in (expand_context_attrs):
// a local file keeps its includer's; a project or component file has its
// project and SHA, the includer's variables and, for a component, its
// component data; a template or remote file has no project and no variables.
func (p *processor) childLevel(f *file, lvl *level, fetched *source.Fetched) *level {
	child := &level{parent: f.location, hasParent: true, noProject: lvl.noProject,
		project: lvl.project, sha: lvl.sha, component: lvl.component, vars: lvl.vars}
	switch f.kind {
	case source.KindTemplate, source.KindRemote:
		child.noProject, child.project, child.sha, child.component, child.vars = true, "", "", nil, nil
	case source.KindProject:
		child.noProject, child.project, child.sha, child.component = false, fetched.Project, fetched.SHA, nil
	case source.KindComponent:
		child.noProject, child.project, child.sha = false, fetched.Project, fetched.SHA
		e := p.graph.Edges[f.edge].Lock
		child.component = sync.OnceValue(func() *tree.Node { return p.componentData(e) })
	}
	return child
}

// lockGet asks the external source for req on behalf of f. A Get error is
// recorded as its SRC diagnostic and f is not followed; the entry is kept
// on f's edge otherwise.
//
// A request any field of which was expanded from a masked variable is never
// made (ADR-0014, amendment of 2026-12-18): the value would go to the
// network and into the lockfile. The include is not checked (TOOL001), and
// the message shows it as written. Nor is one that holds a masked value
// written literally: its entry could only be written scrubbed, and then
// never be found.
func (p *processor) lockGet(f *file, lvl *level, req lock.Request) (*lock.Entry, []byte, bool) {
	if p.maskedRefused(f, lvl, req) {
		return nil, nil, false
	}
	e, b, err := p.opts.External.Get(p.ctx, req)
	if err != nil {
		f.status = EdgeUnsupported
		p.add(p.lockDiag(err, f.loc, lvl, f.shown))
		return nil, nil, false
	}
	if f.edge >= 0 {
		p.graph.Edges[f.edge].Lock = e
	}
	return e, b, true
}

// maskedRefused reports, as not checked, an include whose request a masked
// variable went into, or holds a masked value literally: resolving it would
// write the value, or what it names, to the lockfile (and, for an external
// one, send it).
func (p *processor) maskedRefused(f *file, lvl *level, req lock.Request) bool {
	names := f.loc.maskedVars(lvl.vars)
	if len(names) == 0 {
		return p.literalRefused(f, req)
	}
	f.status = EdgeUnsupported
	p.unsupported("include.masked-variable", f.loc, fmt.Sprintf(
		"%s include %s uses the masked variable %s: it is not resolved, as that would send the value over the network or write it to %s",
		f.kind, f.loc.writtenForm(lvl), strings.Join(names, ", "), lock.FileName))
	return true
}

// literalRefused is maskedRefused for a masked value the request holds with
// no variable reference, in a form the lockfile's scrubber (vars.Scrub)
// masks. Every masked variable of the context counts, those the include's
// own level does not see too: the scrubber knows them all.
func (p *processor) literalRefused(f *file, req lock.Request) bool {
	var names []string
	shown, spans := f.loc.asWritten(), false
	for _, v := range p.opts.Variables {
		if !v.Masked || vars.Scrub(req.Location(), vars.Collection{v}) == req.Location() {
			continue
		}
		if !slices.Contains(names, v.Key) {
			names = append(names, v.Key)
		}
		// A project path is downcased on its way to the request, so its written
		// form may hold the value in another case.
		s := vars.Scrub(shown, vars.Collection{v})
		s = regexp.MustCompile("(?i)"+regexp.QuoteMeta(v.Value)).ReplaceAllLiteralString(s, vars.Mask(v.Value, vars.Collection{v}))
		spans = spans || s == shown
		shown = s
	}
	if len(names) == 0 {
		return false
	}
	what := f.kind.String() + " include"
	if !spans { // a value that spans keys would show in them
		what += " " + vars.Scrub(shown, p.opts.Variables)
	}
	f.status = EdgeUnsupported
	p.unsupported("include.masked-variable", f.loc, fmt.Sprintf(
		"%s: the value of the masked variable %s appears literally in it: it is not resolved, as that would write the value to %s; if the value is no secret, do not mark the variable masked in the context file",
		what, strings.Join(names, ", "), lock.FileName))
	return true
}

// lockDiag is the SRC diagnostic of a failed Get for the include entry l.
func (p *processor) lockDiag(err error, l *location, lvl *level, shown string) diag.Diagnostic {
	code := diag.SRCFetch
	var le *lock.Error
	if errors.As(err, &le) {
		code = le.Code()
	}
	return diag.New(code, l.path, spanPtr(l.span)).WithStage(prov.StageIncluded).
		WithRelated(chainRelated(lvl.chain)...).WithMessage(err.Error() + chainSuffix(lvl.chain, shown))
}

// treeFiles lists the files of the project of lvl, a project other than the
// analysed one, from its locked project-tree entry.
func (p *processor) treeFiles(lvl *level) ([]string, error) {
	e, b, err := p.opts.External.Get(p.ctx, lock.ProjectTree(lvl.project, lvl.sha))
	if err != nil {
		return nil, err
	}
	if e.Outcome != lock.Found {
		return nil, fmt.Errorf("%s: %s", e.Key, e.Outcome)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"), nil
}

// fetchForeignLocal reads a local file of the project of lvl (a project or
// component file's own includes) from the lock, at the context's SHA.
func (p *processor) fetchForeignLocal(f *file, lvl *level) (*source.Fetched, bool) {
	e, b, ok := p.lockGet(f, lvl, lock.ProjectFile(lvl.project, lvl.sha, f.location))
	if !ok {
		return nil, false
	}
	switch {
	case e.Outcome == lock.FileEmpty || e.Outcome == lock.Found && source.Blank(b):
		f.errs = append(f.errs, p.fileDiag(diag.SRCEmpty, f, lvl,
			fmt.Sprintf("Local file `%s` is empty!", f.shown),
			fmt.Sprintf("%s of %s is empty", f.shown, lvl.project)))
		return nil, false
	case e.Outcome != lock.Found:
		f.errs = append(f.errs, p.fileDiag(diag.SRCNotFound, f, lvl,
			fmt.Sprintf("Local file `%s` does not exist!", f.shown),
			fmt.Sprintf("%s does not exist in %s at %s (lock entry %s)", f.shown, lvl.project, lvl.sha, e.Key)))
		return nil, false
	}
	return &source.Fetched{Location: f.shown, Display: fmt.Sprintf("%s@%.12s:%s", lvl.project, lvl.sha, f.shown),
		Project: lvl.project, Ref: lvl.sha, SHA: lvl.sha, Bytes: b}, true
}

// projectName and projectRef are File::Project's project_name (the first
// element of an Array, to_s, downcased) and ref_name (HEAD when absent) of
// the location l.
func (p *processor) projectName(l *location) string {
	name := l.get("project")
	if name != nil && name.Kind() == tree.KindSeq {
		if name.Len() == 0 {
			name = nil
		} else {
			name = name.Item(0)
		}
	}
	return strings.ToLower(rubyToS(name, p.opts.Profile.RubyAtLeast("3.4")))
}

func (p *processor) projectRef(l *location) string {
	if r := l.get("ref"); r != nil {
		return rubyToS(r, p.opts.Profile.RubyAtLeast("3.4"))
	}
	return "HEAD"
}

// projectExtra is File::Project#metadata's extra: the masked project name
// and ref, derived from the location's display.
func (p *processor) projectExtra(f *file, lvl *level) *tree.Map {
	inject := func(reason string) tree.Meta {
		return tree.Meta{Deriv: prov.Inject(prov.StageIncluded, prov.InjectDetail{Reason: reason, Upstream: "lib/gitlab/ci/config/external/file/project.rb:41"})}
	}
	str := func(name, value string) *tree.Node {
		if n := f.loc.get(name); n != nil {
			return tree.NewStr(value, tree.Meta{Span: n.Span(), Deriv: n.Derivation()})
		}
		return tree.NewStr(value, inject(name+" defaults to "+value))
	}
	view := f.loc.view()
	b := tree.NewMapBuilder(2)
	b.Set(tree.NewSym("project", inject("include metadata key")), str("project", vars.Mask(p.projectName(view), lvl.vars)))
	b.Set(tree.NewSym("ref", inject("include metadata key")), str("ref", vars.Mask(p.projectRef(view), lvl.vars)))
	return b.Freeze()
}

// fetchProject is File::Project#validate_context! and
// #validate_content_presence! on the locked request.
func (p *processor) fetchProject(f *file, lvl *level) (*source.Fetched, bool) {
	name, ref := p.projectName(f.loc), p.projectRef(f.loc)
	e, b, ok := p.lockGet(f, lvl, lock.ProjectFile(name, ref, f.location))
	if !ok {
		return nil, false
	}
	// No masked variable went into name or ref (lockGet): MaskSecret masks
	// only a value written as it is.
	mName, mRef := vars.Mask(name, lvl.vars), vars.Mask(ref, lvl.vars)
	fail := func(code diag.Code, gitlab string) (*source.Fetched, bool) {
		f.errs = append(f.errs, p.fileDiag(code, f, lvl, gitlab, gitlab+" (lock entry "+e.Key+")"))
		return nil, false
	}
	switch {
	case e.Outcome == lock.ProjectNotFound:
		return fail(diag.INCProjectNotFound, fmt.Sprintf("Project `%s` not found or access denied! Make sure any includes in the pipeline configuration are correctly defined.", mName))
	case e.Outcome == lock.RefNotFound:
		return fail(diag.INCProjectRef, fmt.Sprintf("Project `%s` reference `%s` does not exist!", mName, mRef))
	case e.Outcome == lock.FileNotFound:
		return fail(diag.INCProjectFile, fmt.Sprintf("Project `%s` file `%s` does not exist!", mName, f.shown))
	case e.Outcome == lock.FileEmpty || e.Outcome == lock.Found && source.Blank(b):
		return fail(diag.INCProjectFileEmpty, fmt.Sprintf("Project `%s` file `%s` is empty!", mName, f.shown))
	case e.Outcome != lock.Found:
		return p.badOutcome(f, e)
	}
	project, sha := e.Resolved["project"], e.Resolved["sha"]
	return &source.Fetched{Location: f.shown, Display: fmt.Sprintf("project:%s@%s:%s", project, mRef, f.shown),
		Project: project, Ref: mRef, SHA: sha, Bytes: b}, true
}

// fetchLimit is GitLab's limit on fetching, in seconds (Config#fetch_timeout,
// lib/gitlab/ci/config.rb:303-311).
//
// shortcut: 30 is the default of Config::TIMEOUT_SECONDS (config.rb:13). An
// instance may set 0 to 60 with the environment variable
// GITLAB_CI_CONFIG_FETCH_TIMEOUT_SECONDS, which the tool cannot know; read it from
// the profile if that ever takes it.
func (p *processor) fetchLimit() int {
	if p.opts.Profile.FeatureFlag("ci_config_fetch_timeout_override") {
		return 90 // Config::OVERRIDE_TIMEOUT_SECONDS
	}
	return 30
}

// refusalWait is how long GitLab waits on a refused URL: it sleeps 1 and then 2
// seconds between its three attempts, one include after the other. The deadline is
// checked before every attempt, so the third attempt at the URL that takes the
// waits to the limit raises. Recorded: testdata/compat/include-forms/
// remote-url-ssh-{nine,ten,override-twenty-nine,override-thirty}.
const refusalWait = 3

// timeOut is Context::TimeoutError: it stops the whole tree, and its message
// replaces the errors the files have collected.
func (p *processor) timeOut(f *file, lvl *level) {
	const msg = "Request timed out when fetching configuration files."
	d := p.fileDiag(diag.INCTimeout, f, lvl, msg,
		fmt.Sprintf("GitLab waits %d seconds on each of %d refused remote URLs, past its %d second limit at %s", refusalWait, p.refused, p.fetchLimit(), f.shown))
	p.aborted, p.timedOut = true, &d
	p.add(d)
}

// fetchRemote is File::Remote#content and validate_content_presence! on the
// locked body: the recorded HTTP failure, the integrity check, then Base's
// presence check, on the text its charset gives. cache: has no effect offline.
func (p *processor) fetchRemote(f *file, lvl *level) (*source.Fetched, bool) {
	if rubyPresent(f.loc.get("cache")) {
		p.add(diag.New(diag.LINTRemoteCache, f.loc.path, spanPtr(f.loc.span)).WithStage(prov.StageIncluded).
			WithMessagef("%s: cache: has no effect offline: the locked body is read; gitlab-ci-tool lock --update fetches it again", f.shown))
	}
	refuse := func(code diag.Code, gitlab string) (*source.Fetched, bool) {
		f.errs = append(f.errs, p.fileDiag(code, f, lvl, gitlab, gitlab))
		return nil, false
	}
	switch u := readRemoteURL(f.location); {
	case u.raises != "":
		// The URL is not shown: it may hold a masked value literally (literalRefused).
		what := fmt.Sprintf("a remote URL of more than %d characters, or that is not a valid RFC 3986 URI (a space, a character outside ASCII, a stray %% or bracket, ...)", maxURLLength)
		if u.raises == noRequestPath {
			what = "a remote URL with no slash after its scheme"
		}
		p.fileCrash(diag.INCRemoteURI, f, lvl, u.raises, what)
		return nil, false
	case u.scheme:
		// Counted while GitLab still runs: a nested list that failed has stopped it.
		if !p.failed {
			if p.refused++; p.refused*refusalWait >= p.fetchLimit() {
				p.timeOut(f, lvl)
				return nil, false
			}
		}
		return refuse(diag.INCRemoteScheme, fmt.Sprintf("Remote file `%s` could not be fetched after 3 attempts because of HTTP error!", f.shown))
	case u.blocked != "":
		return refuse(diag.INCRemoteBlocked, "Remote file could not be fetched because URL is blocked: "+u.blocked+"!")
	}
	e, b, ok := p.lockGet(f, lvl, lock.Remote(f.location))
	if !ok {
		return nil, false
	}
	fail := func(code diag.Code, gitlab string) (*source.Fetched, bool) {
		f.errs = append(f.errs, p.fileDiag(code, f, lvl, gitlab, gitlab+" (lock entry "+e.Key+")"))
		return nil, false
	}
	switch {
	case e.Outcome == lock.HTTPStatus && e.Failure != nil:
		return fail(diag.INCRemoteHTTP, fmt.Sprintf("Remote file `%s` could not be fetched after 1 attempt because of HTTP code `%d` error!", f.shown, e.Failure.Status))
	case e.Outcome == lock.EmptyResponse || e.Outcome == lock.Found && len(b) == 0:
		return fail(diag.INCRemoteEmpty, fmt.Sprintf("Remote file `%s` could not be fetched because the response was empty!", f.shown))
	case e.Outcome != lock.Found:
		return p.badOutcome(f, e)
	}
	if integrity := f.loc.get("integrity"); truthy(integrity) {
		want, ok := rubyString(integrity)
		if !ok {
			// String#delete_prefix on another class raises NoMethodError.
			f.status = EdgeUnsupported
			p.unsupported("include.remote", f.loc, fmt.Sprintf("%s: an integrity that is not a string is not checked", f.shown))
			return nil, false
		}
		sum := sha256.Sum256(b)
		if base64.StdEncoding.EncodeToString(sum[:]) != strings.TrimPrefix(want, "sha256-") {
			return fail(diag.INCRemoteIntegrity, fmt.Sprintf("Remote file `%s` failed integrity check!", f.shown))
		}
	}
	fetched, crash, why := readCharset(e, b, p.opts.Profile.MaxYAMLSizeBytes)
	switch {
	case why != "":
		f.status = EdgeUnsupported
		p.unsupported("include.remote", f.loc, f.shown+": "+why)
		return nil, false
	case crash != "":
		p.fileCrash(diag.INCRemoteCharset, f, lvl, "ArgumentError", f.shown+": "+crash)
		return nil, false
	}
	if source.Blank(b) {
		return fail(diag.SRCNotFound, fmt.Sprintf("Included file `%s` is empty or does not exist!", f.shown))
	}
	fetched.Location, fetched.Display = f.shown, f.shown
	return fetched, true
}

// partialVersion is InstancePath::SHORTHAND_SEMVER_PATTERN (Ruby's ^ and $
// match at lines); fullSHA is Gitlab::Git::COMMIT_ID.
var (
	partialVersion = regexp.MustCompile(`(?m)^\d+(\.\d+)?$`)
	fullSHA        = regexp.MustCompile(`^[0-9a-fA-F]{40}(?:[0-9a-fA-F]{24})?$`)
)

// fetchComponent is File::Component#validate_context! and
// #validate_content_presence! on the locked resolution
// (docs/explanation/decisions/0013-component-version-resolution.md): lock
// resolved the address, check reads what it pinned.
func (p *processor) fetchComponent(f *file, lvl *level) (*source.Fetched, bool) {
	if lvl.noProject {
		f.errs = append(f.errs, p.fileDiag(diag.INCComponentNoProject, f, lvl,
			"Unable to use components outside of a project context",
			fmt.Sprintf("%s is included from a template or remote file, which has no project", f.shown)))
		return nil, false
	}
	e, b, ok := p.lockGet(f, lvl, lock.Component(f.location))
	if !ok {
		return nil, false
	}
	switch {
	case e.Outcome == lock.ComponentError && e.Failure != nil:
		// FetchService's error_prefix names the address unmasked; no masked
		// variable went into it (lockGet).
		msg := fmt.Sprintf("Component '%s' - %s", f.shown, e.Failure.Message)
		f.errs = append(f.errs, p.fileDiag(diag.INCComponent, f, lvl, msg, msg+" (lock entry "+e.Key+")"))
		return nil, false
	case e.Outcome != lock.Found:
		return p.badOutcome(f, e)
	}
	r := e.Resolved
	version := r["version"]
	if version == "" {
		version = "no catalog version"
	}
	if ref := r["reference"]; ref == "~latest" || partialVersion.MatchString(ref) || r["step"] == "ref" && !fullSHA.MatchString(ref) {
		pinned := r["version"]
		if pinned == "" {
			pinned = r["sha"]
		}
		p.add(diag.New(diag.LINTFloatingComponent, f.loc.path, spanPtr(f.loc.span)).WithStage(prov.StageIncluded).
			WithMessagef("%s: the reference %s floats: lock pinned it to %s on %s; gitlab-ci-tool lock --update resolves it again", f.shown, ref, pinned, e.ResolvedAt))
	}
	return &source.Fetched{Location: f.shown,
		Display: fmt.Sprintf("component:%s (%s, step %s, %s@%s:%s)", f.shown, version, r["step"], r["project"], r["sha"], r["path"]),
		Project: r["project"], Ref: r["reference"], SHA: r["sha"], Bytes: b}, true
}

// badOutcome reports a lock entry whose outcome the include type does not
// define (the lockfile's reader checks outcomes per type, so only a Source
// of its own can serve one).
func (p *processor) badOutcome(f *file, e *lock.Entry) (*source.Fetched, bool) {
	f.status = EdgeUnsupported
	p.unsupported("include."+f.kind.String(), f.loc, fmt.Sprintf("%s: lock entry %s has outcome %q, which a %s include does not define", f.shown, e.Key, e.Outcome, f.kind))
	return nil, false
}

// componentData is the component data of a locked component
// (File::Component#component_attrs, sliced to Header::Component's values):
// name, sha, version (nil without a catalog version) and reference. Each value
// is a parse of the lockfile it is read from. An entry lock has just resolved
// is in no file yet: its values are positioned in a lockfile that holds it
// alone, written as lock writes one. So are the values of an entry the file
// does not write under their names. That text is not the file on disk, and its
// document is named after the entry, so that no position claims a line there.
func (p *processor) componentData(e *lock.Entry) *tree.Node {
	if e.File != nil {
		if n := p.componentIn(e.File, lock.FileName, e); n != nil {
			return n
		}
	}
	return p.componentIn((&lock.File{Entries: []*lock.Entry{e}}).Marshal(), fmt.Sprintf("lock entry %q as lock writes it", e.Key), e)
}

// componentIn is e's component data as the lockfile text writes it; nil when
// a value is not found there (encoding/json, which read the entry, also takes
// a field name in another case).
func (p *processor) componentIn(text []byte, name string, e *lock.Entry) *tree.Node {
	for _, it := range p.lockEntries(text, name) {
		if it.Kind() != tree.KindMap {
			continue
		}
		key, _ := it.Map().Get("key")
		resolved, _ := it.Map().Get("resolved")
		if key == nil || resolved == nil || resolved.Kind() != tree.KindMap {
			continue
		}
		if s, _ := key.Text(); s != e.Key {
			continue
		}
		b := tree.NewMapBuilder(4)
		for k, v := range resolved.Map().All() {
			name, _ := k.Sym()
			if !slices.Contains([]string{"name", "sha", "version", "reference"}, name) {
				continue
			}
			if name == "version" && e.Resolved[name] == "" {
				v = tree.NewNull(tree.Meta{Span: v.Span(), Deriv: v.Derivation()})
			}
			b.Set(k, v)
		}
		if m := b.Freeze(); m.Len() == 4 {
			return tree.NewMap(m, tree.Meta{Span: resolved.Span(), Deriv: resolved.Derivation()})
		}
	}
	return nil
}

// lockEntries reads the entries of the lockfile text, a document of the run
// from then on. The entries of one file share their text, which is read once.
func (p *processor) lockEntries(text []byte, name string) []*tree.Node {
	if es, ok := p.lockItems[&text[0]]; ok {
		return es
	}
	doc := p.opts.Registry.Register(source.Document{Kind: source.KindInline, Location: name, Display: name, Bytes: text})
	var items []*tree.Node
	if root, err := yamlx.JSON(text, 0, yamlx.NewLocator(doc.ID, text)); err == nil {
		if es, _ := root.Map().Get("entries"); es != nil {
			items = es.ItemSlice()
		}
	}
	if p.lockItems == nil {
		p.lockItems = map[*byte][]*tree.Node{}
	}
	p.lockItems[&text[0]] = items
	return items
}
