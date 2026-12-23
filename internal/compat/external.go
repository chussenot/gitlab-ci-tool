package compat

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// world is what external.yaml declares outside the case's repository, as
// the oracle's stand-ins serve it to GitLab's code
// (tools/oracle/lib/fake_project.rb, OracleFake::World): remote responses
// by URL, and other projects by downcased full path.
type world struct {
	remote   map[string]response
	projects map[string]*fakeProject
}

type response struct {
	status            int
	body, contentType string
}

type fakeProject struct {
	path          string
	defaultBranch string
	downloadCode  bool
	refs          map[string]string
	commits       map[string]map[string]string
}

// The server_fqdn of the oracle's instance (http://localhost), which a
// component address starts with.
const oracleFQDN = "localhost"

// ExternalSource is the lock.Source the case's external.yaml stands for: a
// lock.Session, with no previous lockfile, whose resolver answers from the
// declared world, in memory, with a clock fixed at the epoch. It is what
// GenerateLock locks; the replay reads the committed lockfile instead
// (LockedSource).
func (c *Case) ExternalSource() (lock.Source, error) {
	w, err := parseWorld(c.External)
	if err != nil {
		return nil, err
	}
	return &lock.Session{Resolver: w, Now: func() time.Time { return time.Unix(0, 0) }}, nil
}

func parseWorld(text string) (*world, error) {
	w := &world{remote: map[string]response{}, projects: map[string]*fakeProject{}}
	if strings.TrimSpace(text) == "" {
		return w, nil
	}
	doc, ds := yamlx.Construct([]byte(text), yamlx.Options{})
	if doc == nil {
		return nil, fmt.Errorf("external.yaml: %s", ds[len(ds)-1].Message)
	}
	root := doc.Raw()
	if root == nil || root.Kind() == tree.KindNull { // a document of comments only
		return w, nil
	}
	if root.Kind() != tree.KindMap {
		return nil, fmt.Errorf("external.yaml: not a mapping")
	}
	for k, v := range root.Map().All() {
		key, _ := k.Str()
		switch key {
		case "changes", "compare_to":
		case "remote":
			if err := eachString("remote", v, func(url string, spec *tree.Node) error {
				r := response{status: 200}
				if s, ok := field(spec, "status"); ok {
					n, ok := s.Int()
					if !ok {
						return fmt.Errorf("remote: %s: status must be an integer", url)
					}
					r.status = int(n)
				}
				if b, ok := field(spec, "body"); ok {
					if r.body, ok = b.Str(); !ok {
						raw, isBytes := b.Bytes() // !!binary: a body that is not UTF-8
						r.body, ok = string(raw), isBytes
					}
					if !ok {
						return fmt.Errorf("remote: %s: body must be a string", url)
					}
				}
				if c, ok := field(spec, "content_type"); ok {
					if r.contentType, ok = c.Str(); !ok {
						return fmt.Errorf("remote: %s: content_type must be a string", url)
					}
				}
				w.remote[url] = r
				return nil
			}); err != nil {
				return nil, err
			}
		case "projects":
			if err := eachString("projects", v, func(path string, spec *tree.Node) error {
				p, err := parseProject(path, spec)
				if err == nil {
					w.projects[strings.ToLower(path)] = p
				}
				return err
			}); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("external.yaml: unknown key %s", k)
		}
	}
	return w, nil
}

func parseProject(path string, spec *tree.Node) (*fakeProject, error) {
	p := &fakeProject{path: path, defaultBranch: "main", downloadCode: true, refs: map[string]string{}, commits: map[string]map[string]string{}}
	if b, ok := field(spec, "default_branch"); ok {
		p.defaultBranch, _ = b.Str()
	}
	if d, ok := field(spec, "download_code"); ok {
		v, _ := d.Bool()
		p.downloadCode = v
	}
	refs, _ := field(spec, "refs")
	if err := eachString("refs", refs, func(name string, sha *tree.Node) error {
		s, ok := sha.Str()
		if !ok {
			return fmt.Errorf("projects: %s: refs: %s: quote the SHA", path, name)
		}
		p.refs[name] = s
		return nil
	}); err != nil {
		return nil, err
	}
	commits, _ := field(spec, "commits")
	return p, eachString("commits", commits, func(sha string, files *tree.Node) error {
		p.commits[sha] = map[string]string{}
		return eachString("commits", files, func(name string, content *tree.Node) error {
			s, ok := content.Str()
			if !ok {
				return fmt.Errorf("projects: %s: %s: content must be a string", path, name)
			}
			p.commits[sha][name] = s
			return nil
		})
	})
}

func field(n *tree.Node, name string) (*tree.Node, bool) {
	if n == nil || n.Kind() != tree.KindMap {
		return nil, false
	}
	return n.Map().GetStr(name)
}

// eachString calls fn for each entry of the mapping n, whose keys must be
// strings; a nil n has none.
func eachString(where string, n *tree.Node, fn func(string, *tree.Node) error) error {
	if n == nil || n.Kind() == tree.KindNull {
		return nil
	}
	if n.Kind() != tree.KindMap {
		return fmt.Errorf("external.yaml: %s must be a mapping", where)
	}
	for k, v := range n.Map().All() {
		key, ok := k.Str()
		if !ok {
			return fmt.Errorf("external.yaml: %s: quote the keys", where)
		}
		if err := fn(key, v); err != nil {
			return err
		}
	}
	return nil
}

// commit is Repository#commit(ref)&.id on the declared refs and commits:
// HEAD, a ref name, then a full commit SHA; "" when none matches.
func (p *fakeProject) commit(ref string) string {
	switch {
	case ref == "HEAD":
		return p.refs[p.defaultBranch]
	case p.refs[ref] != "":
		return p.refs[ref]
	case p.commits[ref] != nil:
		return ref
	}
	return ""
}

// validRef is Gitlab::Git::Commit.valid?: such a ref is never looked up.
func validRef(ref string) bool {
	return !strings.HasPrefix(ref, "-") && !strings.ContainsAny(ref, ":\x00 \t\n\v\f\r")
}

// Resolve implements lock.Resolver: the answers of the online sources,
// computed on the declared world. A response the oracle cannot record (a
// redirect) or that lock refuses to lock (a 5xx) is an error.
func (w *world) Resolve(_ context.Context, req lock.Request) (*lock.Resolution, error) {
	switch req.Type {
	case lock.TypeRemote:
		r, ok := w.remote[req.URL]
		switch {
		case !ok:
			return nil, fmt.Errorf("remote URL %s is not declared in external.yaml", req.URL)
		case r.status >= 200 && r.status < 300:
			if r.body == "" {
				return &lock.Resolution{Outcome: lock.EmptyResponse, Failure: &lock.Failure{}}, nil
			}
			return &lock.Resolution{Outcome: lock.Found, Content: []byte(r.body), Resolved: map[string]string{"url": req.URL},
				Charset: lock.CharsetOf(r.contentType, []byte(r.body))}, nil
		case r.status >= 400 && r.status < 500:
			return &lock.Resolution{Outcome: lock.HTTPStatus, Failure: &lock.Failure{Status: r.status}}, nil
		}
		return nil, fmt.Errorf("HTTP %d from %s is not locked", r.status, req.URL)
	case lock.TypeProjectFile, lock.TypeProjectTree:
		p, sha, fail := w.projectAt(req.Project, req.Ref)
		if fail != nil {
			return fail, nil
		}
		files := p.commits[sha]
		if req.Type == lock.TypeProjectTree {
			var b strings.Builder
			names := slices.Sorted(maps.Keys(files))
			for _, name := range names {
				b.WriteString(name + "\n")
			}
			return &lock.Resolution{Outcome: lock.Found, Content: []byte(b.String()), Resolved: map[string]string{"project": p.path, "sha": sha}}, nil
		}
		content, ok := files[req.File]
		switch {
		case !ok:
			return failed(lock.FileNotFound), nil
		case source.Blank([]byte(content)):
			return failed(lock.FileEmpty), nil
		}
		return &lock.Resolution{Outcome: lock.Found, Content: []byte(content),
			Resolved: map[string]string{"project": p.path, "sha": sha, "file": req.File}}, nil
	case lock.TypeComponent:
		return w.component(req.Address), nil
	}
	return nil, fmt.Errorf("%s requests are not modelled", req.Type)
}

func (w *world) projectAt(path, ref string) (*fakeProject, string, *lock.Resolution) {
	p := w.projects[strings.ToLower(path)]
	if p == nil || !p.downloadCode {
		return nil, "", failed(lock.ProjectNotFound)
	}
	sha := ""
	if validRef(ref) {
		sha = p.commit(ref)
	}
	if sha == "" {
		return nil, "", failed(lock.RefNotFound)
	}
	return p, sha, nil
}

func failed(outcome string) *lock.Resolution {
	return &lock.Resolution{Outcome: outcome, Failure: &lock.Failure{}}
}

// shorthandSemver is FetchService's SHORTHAND_SEMVER_PATTERN; Ruby's ^ and
// $ match at lines.
var shorthandSemver = regexp.MustCompile(`(?m)^\d+(\.\d+)?$`)

// component is the online gitlab source's resolution (ADR-0013) on the
// declared world, where no project is a catalog resource, none has a
// release and no component is bundled: the SHA comes from a ref.
func (w *world) component(address string) *lock.Resolution {
	fail := func(msg string) *lock.Resolution {
		return &lock.Resolution{Outcome: lock.ComponentError, Failure: &lock.Failure{Message: msg}}
	}
	prefix := oracleFQDN + "/"
	if !strings.Contains(address, "@") || !strings.HasPrefix(address, prefix) {
		return fail("the component path is not supported")
	}
	full, ref, _ := strings.Cut(address, "@")
	instance := strings.TrimPrefix(full, prefix)
	i := strings.LastIndex(instance, "/")
	if strings.HasPrefix(instance, "/") || i < 0 {
		return fail("content not found")
	}
	path, name := instance[:i], instance[i+1:]
	if p := w.projects[strings.ToLower(path)]; p != nil {
		if !p.downloadCode {
			// InstancePath#fetch_content!'s AccessDeniedError, for a user who is not external.
			return fail("project does not exist or you don't have sufficient permissions")
		}
		sha := ""
		if validRef(ref) {
			sha = p.commit(ref)
		}
		for _, tp := range []string{"templates/" + name + ".yml", "templates/" + name + "/template.yml"} {
			if b, ok := p.commits[sha][tp]; sha != "" && ok && !source.Blank([]byte(b)) {
				return &lock.Resolution{Outcome: lock.Found, Content: []byte(b), Resolved: map[string]string{
					"project": p.path, "sha": sha, "path": tp, "name": name, "version": "", "reference": ref, "step": "ref"}}
			}
		}
		switch {
		case ref == "~latest":
			return fail("The ~latest version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead.")
		case shorthandSemver.MatchString(ref):
			return fail("The partial semantic version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead.")
		}
	}
	return fail("content not found")
}
