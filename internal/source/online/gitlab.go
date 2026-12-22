// Upstream: lib/gitlab/ci/components/instance_path.rb
// Upstream: lib/gitlab/ci/config/external/file/project.rb:53-112
// Upstream: lib/gitlab/git/commit.rb:492-499
// Upstream: app/models/ci/catalog/resources/version.rb:28-62
// Upstream: app/models/packages/sem_ver.rb
// Upstream: lib/gitlab/regex/packages.rb:234-284

package online

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// maxBytes caps an API answer and a repository file: Gitaly's blob limit.
const maxBytes = source.DefaultMaxBytes

// maxPages caps a paginated answer, at 100 items a page: more than the
// 149,000 tree entries of gitlab-org/gitlab. Past it the request is not
// resolved; the list is never cut short.
const maxPages = 2000

func tooManyPages(what string) error {
	return fmt.Errorf("%s does not end within %d pages of 100", what, maxPages)
}

// gitLab reads GitLab's REST API (projects, commits, files, tree, releases)
// and, for catalog versions and bundled components, its GraphQL API, as the
// token's user. The answers stand in for the database and Gitaly reads of
// the code at the pin; their shapes were recorded from a live 19.7.0-ee
// instance (docs/explanation/decisions/0013-component-version-resolution.md,
// "What was observed").
type gitLab struct {
	fqdn, base, token string
	// baseErr refuses every request when fqdn is not a plain host.
	baseErr error
	client  *http.Client
	bundles bundleList
}

func (g *gitLab) header() http.Header {
	h := http.Header{"Accept": {"application/json"}}
	if g.token != "" {
		h.Set("Private-Token", g.token)
	}
	return h
}

// errForbidden is a 403: the project is visible to the token's user, its
// repository is not (a guest of a private project).
var errForbidden = errors.New("the token's user cannot read the repository (HTTP 403)")

// api GETs path under /api/v4 and decodes a 200 answer into out. It returns
// false, nil for 400 and 404 (not found, or not visible to the token's
// user, which the API does not tell apart), errForbidden for 403, and an
// error for anything that is not an answer GitLab would give the same way
// again.
func (g *gitLab) api(ctx context.Context, path string, out any) (bool, error) {
	_, ok, err := g.apiPage(ctx, path, out)
	return ok, err
}

// apiPage is api, with the cursor of the next page of a keyset-paginated
// list, "" on the last one.
func (g *gitLab) apiPage(ctx context.Context, path string, out any) (string, bool, error) {
	if g.baseErr != nil {
		return "", false, g.baseErr
	}
	code, header, body, err := get(ctx, g.client, g.base+"/api/v4"+path, g.header(), maxBytes)
	if ok, err := status(code, err); !ok || err != nil {
		return "", false, err
	}
	next := header.Get("X-Next-Cursor")
	if raw, isRaw := out.(*[]byte); isRaw {
		*raw = body
		return next, true, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return "", false, fmt.Errorf("GET %s: %w", path, err)
	}
	return next, true, nil
}

func status(code int, err error) (bool, error) {
	switch {
	case err != nil:
		return false, err
	case code == http.StatusOK:
		return true, nil
	case code == http.StatusNotFound || code == http.StatusBadRequest:
		return false, nil
	case code == http.StatusForbidden:
		return false, errForbidden
	case code == http.StatusUnauthorized:
		return false, errors.New("the server refused the token (HTTP 401)")
	}
	return false, fmt.Errorf("HTTP %d", code)
}

type project struct {
	ID         int    `json:"id"`
	Path       string `json:"path_with_namespace"`
	Visibility string `json:"visibility"`
}

// project looks a project up by full path, nil when the token's user does
// not see it; a moved project's answer is its new path (the API answers 301
// to /api/v4/projects/<id> on the same host). A guest gets the project, so a
// 403 here is the token's scope, never GitLab's answer for the include.
func (g *gitLab) project(ctx context.Context, path string) (*project, error) {
	var p project
	if ok, err := g.api(ctx, "/projects/"+url.PathEscape(path), &p); !ok {
		if errors.Is(err, errForbidden) {
			return nil, fmt.Errorf("the server refused to show project %s (HTTP 403): the token's scope may lack read_api", path)
		}
		return nil, err
	}
	return &p, nil
}

// commit is Project#commit(ref)&.id: "" when no commit has that name.
func (g *gitLab) commit(ctx context.Context, id int, ref string) (string, error) {
	var c struct {
		ID string `json:"id"`
	}
	if ok, err := g.api(ctx, fmt.Sprintf("/projects/%d/repository/commits/%s", id, url.PathEscape(ref)), &c); !ok {
		return "", err
	}
	return c.ID, nil
}

// file returns a file's bytes at sha, ok false when there is none.
func (g *gitLab) file(ctx context.Context, id int, path, sha string) ([]byte, bool, error) {
	var b []byte
	ok, err := g.api(ctx, fmt.Sprintf("/projects/%d/repository/files/%s/raw?ref=%s", id, url.PathEscape(path), url.QueryEscape(sha)), &b)
	return b, ok, err
}

// projectFile is File::Project#validate_context! and
// #validate_content_presence!: the project, then the ref, then the file.
// The project is looked up as where_full_path_in does: case-insensitively
// and without following a redirect.
func (g *gitLab) projectFile(ctx context.Context, req lock.Request) (*lock.Resolution, error) {
	p, sha, res, err := g.projectAt(ctx, req.Project, req.Ref)
	if res != nil || err != nil {
		return res, err
	}
	b, ok, err := g.file(ctx, p.ID, req.File, sha)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return failure(lock.FileNotFound), nil
	case source.Blank(b):
		return failure(lock.FileEmpty), nil
	}
	return &lock.Resolution{Outcome: lock.Found, Content: b,
		Resolved: map[string]string{"project": p.Path, "sha": sha, "file": req.File}}, nil
}

// projectAt resolves a project and a ref, or returns the failure GitLab
// reports.
//
// GitLab's message is "not found or access denied" whether the project is
// missing or its code hidden, so for the token's user a 404 on the project
// or a 403 on its repository is that failure, with certainty. Without a
// token the requests are anonymous and the pipeline's user may see more:
// nothing is recorded (ADR-0013, "what lock leaves unresolved").
func (g *gitLab) projectAt(ctx context.Context, path, ref string) (*project, string, *lock.Resolution, error) {
	p, err := g.project(ctx, path)
	if err != nil {
		return nil, "", nil, err
	}
	if p == nil {
		res, err := g.denied(path)
		return nil, "", res, err
	}
	if !strings.EqualFold(p.Path, path) {
		// Moved: where_full_path_in follows no redirect, for anyone.
		return nil, "", failure(lock.ProjectNotFound), nil
	}
	sha := ""
	if lockRefOK(ref) {
		sha, err = g.commit(ctx, p.ID, ref)
		if errors.Is(err, errForbidden) {
			// File::Project checks download_code before the ref.
			res, err := g.denied(path)
			return nil, "", res, err
		}
		if err != nil {
			return nil, "", nil, err
		}
	}
	if sha == "" {
		return nil, "", failure(lock.RefNotFound), nil
	}
	return p, sha, nil, nil
}

// projectTree lists the blobs of a project at a ref, bytewise sorted, one
// per line.
func (g *gitLab) projectTree(ctx context.Context, req lock.Request) (*lock.Resolution, error) {
	p, sha, res, err := g.projectAt(ctx, req.Project, req.Ref)
	if res != nil || err != nil {
		return res, err
	}
	var paths []string
	for page := 1; ; page++ {
		if page > maxPages {
			return nil, tooManyPages("the tree of " + p.Path)
		}
		var items []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		}
		ok, err := g.api(ctx, fmt.Sprintf("/projects/%d/repository/tree?ref=%s&recursive=true&per_page=100&page=%d", p.ID, url.QueryEscape(sha), page), &items)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("the tree of %s at %s is not readable", p.Path, sha)
		}
		for _, it := range items {
			if it.Type == "blob" {
				paths = append(paths, it.Path)
			}
		}
		if len(items) < 100 {
			break
		}
	}
	slices.Sort(paths)
	var b bytes.Buffer
	for _, p := range paths {
		b.WriteString(p + "\n")
	}
	return &lock.Resolution{Outcome: lock.Found, Content: b.Bytes(),
		Resolved: map[string]string{"project": p.Path, "sha": sha}}, nil
}

// denied is project-not-found for a token's user, and an error (not
// resolved) for anonymous requests.
func (g *gitLab) denied(path string) (*lock.Resolution, error) {
	if g.token == "" {
		return nil, fmt.Errorf("project %s is not visible, or its repository not readable, without a token; "+
			"the pipeline's user may see it, so nothing is recorded (set the token with --token-env)", path)
	}
	return failure(lock.ProjectNotFound), nil
}

func failure(outcome string) *lock.Resolution {
	return &lock.Resolution{Outcome: outcome, Failure: &lock.Failure{}}
}

// lockRefOK is Gitlab::Git::Commit.valid?: such a ref is never looked up.
func lockRefOK(ref string) bool {
	return !strings.HasPrefix(ref, "-") && !strings.ContainsAny(ref, ":\x00 \t\n\v\f\r")
}

// The component messages of Ci::Components::FetchService, after
// "Component '<address>' - ".
const (
	msgNotSupported = "the component path is not supported"
	msgLatest       = "The ~latest version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead."
	msgPartial      = "The partial semantic version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead."
	msgNotFound     = "content not found"
	msgDenied       = "project does not exist or you don't have sufficient permissions"
)

// shorthand is SHORTHAND_SEMVER_PATTERN; Ruby's ^ and $ match at lines.
var shorthand = regexp.MustCompile(`(?m)^\d+(\.\d+)?$`)

// component is InstancePath#fetch_content! and FetchService's errors, as the
// code at the pin orders them (ADR-0013, option A): a bundled component
// first, then the project (following a redirect), then the SHA from a
// catalog version, a release tag or any ref, then templates/<name>.yml or
// templates/<name>/template.yml at that SHA.
//
// GitLab finds the project and the SHA without a permission check and checks
// download_code only then, so for a project the token's user cannot read
// its answer depends on what that user cannot see: such a component is an
// error (unresolved), never a guessed message.
func (g *gitLab) component(ctx context.Context, address string) (*lock.Resolution, error) {
	res, err := g.componentAt(ctx, address)
	if errors.Is(err, errForbidden) {
		return nil, unknowable(address)
	}
	return res, err
}

// unknowable is the error of a component in a project the token's user
// cannot read, or that does not exist: the API answers both the same way.
func unknowable(address string) error {
	return fmt.Errorf("the project of %s does not exist or the token's user cannot read its repository; "+
		"GitLab answers %q, %q or a non-catalog version message depending on which, so nothing is recorded", address, msgNotFound, msgDenied)
}

func (g *gitLab) componentAt(ctx context.Context, address string) (*lock.Resolution, error) {
	prefix := g.fqdn + "/"
	if !strings.Contains(address, "@") || !strings.HasPrefix(address, prefix) {
		return componentError(msgNotSupported), nil
	}
	full, ref, _ := strings.Cut(address, "@")
	instance := strings.TrimPrefix(full, prefix)
	i := strings.LastIndex(instance, "/")
	if strings.HasPrefix(instance, "/") || i < 0 {
		return componentError(msgNotFound), nil
	}
	path := instance[:i]
	name := strings.TrimPrefix(strings.TrimPrefix(instance, path), "/")
	res, listed, err := g.bundled(ctx, path, name, ref)
	if res != nil || err != nil {
		return res, err
	}
	p, err := g.project(ctx, path)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, unknowable(address)
	}
	catalog, version, sha, tie, err := g.catalogVersion(ctx, p.Path, ref)
	if err != nil {
		return nil, err
	}
	if catalog && !listed {
		if res, err := g.hiddenBundle(ctx, p, path, name, ref, version); res != nil || err != nil {
			return res, err
		}
	}
	// Only now: a bundle, stored once per semver, has settled the tie above.
	if tie != nil {
		return nil, tie
	}
	step := "catalog"
	if sha == "" {
		step = "release"
		if sha, err = g.releaseSHA(ctx, p.ID, ref); err != nil {
			return nil, err
		}
	}
	if sha == "" && lockRefOK(ref) {
		step = "ref"
		if sha, err = g.commit(ctx, p.ID, ref); err != nil {
			return nil, err
		}
	}
	if sha != "" {
		for _, tp := range []string{"templates/" + name + ".yml", "templates/" + name + "/template.yml"} {
			b, ok, err := g.file(ctx, p.ID, tp, sha)
			if err != nil {
				return nil, err
			}
			if ok && !source.Blank(b) {
				return &lock.Resolution{Outcome: lock.Found, Content: b, Resolved: map[string]string{
					"project": p.Path, "sha": sha, "path": tp, "name": name, "version": version, "reference": ref, "step": step}}, nil
			}
		}
	}
	switch {
	case ref == "~latest" && !catalog:
		return componentError(msgLatest), nil
	case shorthand.MatchString(ref) && !catalog:
		return componentError(msgPartial), nil
	}
	return componentError(msgNotFound), nil
}

func componentError(msg string) *lock.Resolution {
	return &lock.Resolution{Outcome: lock.ComponentError, Failure: &lock.Failure{Message: msg}}
}

// releaseSHA is project.releases.find_by_tag(tag)&.sha: the release's
// commit, "" when there is no such release.
func (g *gitLab) releaseSHA(ctx context.Context, id int, tag string) (string, error) {
	var r struct {
		Commit *struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	if ok, err := g.api(ctx, fmt.Sprintf("/projects/%d/releases/%s", id, url.PathEscape(tag)), &r); !ok || r.Commit == nil {
		return "", err
	}
	return r.Commit.ID, nil
}

// catalogQuery reads the published versions of a catalog resource: name is
// the version's semver (Version#name, with its v), commit.sha the release's
// SHA; name: filters by release tag (Version.by_name).
const catalogQuery = `query($fullPath: ID!, $name: String, $after: String) {
  ciCatalogResource(fullPath: $fullPath) {
    versions(name: $name, first: 100, after: $after) {
      nodes { name commit { sha } }
      pageInfo { hasNextPage endCursor }
    }
  }
}`

type catalogNode struct {
	Name   string `json:"name"`
	Commit *struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

// catalogVersion is InstancePath#find_catalog_version: whether the project
// is a catalog resource, and the matched version's name and SHA ("" when no
// version matches). ~latest and a partial version pick the highest published
// version without a prerelease (of that major[.minor]); anything else the
// version whose release tag is ref.
//
// Tags such as 5.0.0 and v5.0.0 are two versions with one semver, and GitLab
// orders by semver alone (Version.latest), so which of them it takes is up to
// the database. tie is then the error of a component the catalog resolves.
func (g *gitLab) catalogVersion(ctx context.Context, fullPath, ref string) (catalog bool, version, sha string, tie, err error) {
	latest := latestRef(ref)
	var name any
	if !latest {
		name = ref
	}
	var nodes []catalogNode
	after := any(nil)
	for page := 1; ; page++ {
		if page > maxPages {
			return false, "", "", nil, tooManyPages("the catalog versions of " + fullPath)
		}
		var out struct {
			Data struct {
				Resource *struct {
					Versions struct {
						Nodes    []catalogNode `json:"nodes"`
						PageInfo struct {
							HasNextPage bool   `json:"hasNextPage"`
							EndCursor   string `json:"endCursor"`
						} `json:"pageInfo"`
					} `json:"versions"`
				} `json:"ciCatalogResource"`
			} `json:"data"`
			Errors []gqlError `json:"errors"`
		}
		if err := g.graphql(ctx, catalogQuery, map[string]any{"fullPath": fullPath, "name": name, "after": after}, &out); err != nil {
			return false, "", "", nil, err
		}
		if out.Data.Resource == nil && unavailable(out.Errors, "ciCatalogResource") {
			// A project that is not a catalog resource: null, with an
			// error on the field.
			return false, "", "", nil, nil
		}
		if len(out.Errors) > 0 {
			return false, "", "", nil, fmt.Errorf("GraphQL: %s", out.Errors[0].Message)
		}
		v := out.Data.Resource.Versions
		nodes = append(nodes, v.Nodes...)
		if !latest || !v.PageInfo.HasNextPage {
			break
		}
		after = v.PageInfo.EndCursor
	}
	best := bestVersion(nodes, ref, latest)
	if best == nil {
		return true, "", "", nil, nil
	}
	if best.Commit == nil || best.Commit.SHA == "" {
		return true, "", "", nil, fmt.Errorf("catalog version %s has no commit", best.Name)
	}
	if latest {
		tie = tied(nodes, best, ref)
	}
	return true, best.Name, best.Commit.SHA, tie, nil
}

// latestRef reports a reference that selects the latest matching version:
// ~latest or a partial version (InstancePath#version_match).
func latestRef(ref string) bool { return ref == "~latest" || shorthand.MatchString(ref) }

// bestVersion is the version ref selects among nodes, nil when none: with
// latest the highest without a prerelease (of that major[.minor]), else the
// first, the nodes being already filtered by name.
func bestVersion(nodes []catalogNode, ref string, latest bool) *catalogNode {
	var best *catalogNode
	var bestV [3]int
	for i := range nodes {
		n := &nodes[i]
		if !latest {
			best = n
			break
		}
		v, pre, ok := parseSemver(n.Name)
		if !ok || pre {
			continue
		}
		if ref != "~latest" {
			parts := strings.SplitN(ref, ".", 2)
			if major, _ := strconv.Atoi(parts[0]); v[0] != major {
				continue
			}
			if len(parts) == 2 {
				if minor, _ := strconv.Atoi(parts[1]); v[1] != minor {
					continue
				}
			}
		}
		if best == nil || slices.Compare(v[:], bestV[:]) > 0 {
			best, bestV = n, v
		}
	}
	return best
}

// tied is an error when another of nodes has best's semver under another name
// or, for tags that differ in their build metadata, at another commit.
func tied(nodes []catalogNode, best *catalogNode, ref string) error {
	v, _, _ := parseSemver(best.Name)
	for _, n := range nodes {
		if w, pre, ok := parseSemver(n.Name); !ok || pre || w != v || n.Commit == nil ||
			n.Name == best.Name && n.Commit.SHA == best.Commit.SHA {
			continue
		}
		return fmt.Errorf("the catalog has %s (commit %s) and %s (commit %s), the same semantic version, "+
			"and which of them GitLab uses for %s is not defined, so nothing is recorded; write an exact version",
			best.Name, best.Commit.SHA, n.Name, n.Commit.SHA, ref)
	}
	return nil
}

type gqlError struct {
	Message string `json:"message"`
	Path    []any  `json:"path"`
}

// unavailable reports whether every error is on field, as GraphQL reports a
// resource that does not exist or the token's user cannot see.
func unavailable(errs []gqlError, field string) bool {
	for _, e := range errs {
		if len(e.Path) != 1 || e.Path[0] != field {
			return false
		}
	}
	return true
}

func (g *gitLab) graphql(ctx context.Context, query string, vars map[string]any, out any) error {
	if g.baseErr != nil {
		return g.baseErr
	}
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base+"/api/graphql", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header = g.header()
	req.Header.Set("Content-Type", "application/json")
	code, _, data, err := do(g.client, req, maxBytes)
	if ok, err := status(code, err); !ok || err != nil {
		if err == nil {
			err = fmt.Errorf("GraphQL: HTTP %d", code)
		}
		return err
	}
	return json.Unmarshal(data, out)
}

// semverRE is Gitlab::Regex.semver_regex, with Version#name's optional v.
var semverRE = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
	`(?:-((?:\d*[a-zA-Z-][0-9a-zA-Z-]*|[1-9]\d*|0)(?:\.(?:\d*[a-zA-Z-][0-9a-zA-Z-]*|[1-9]\d*|0))*))?` +
	`(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

func parseSemver(s string) (v [3]int, prerelease, ok bool) {
	m := semverRE.FindStringSubmatch(s)
	if m == nil {
		return v, false, false
	}
	for i := range v {
		if v[i], ok = atoi(m[i+1]); !ok {
			return v, false, false
		}
	}
	return v, m[4] != "", true
}

func atoi(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil
}
