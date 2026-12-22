// Upstream: lib/gitlab/ci/components/instance_path.rb
// Upstream: app/models/ci/catalog/bundled_resource.rb
// Upstream: app/models/ci/catalog/bundled_resources/version.rb
// Upstream: lib/gitlab/ci/catalog/bundle/format.rb
// Upstream: lib/api/ci/catalog.rb

package online

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// Step 3 of ADR-0013: GitLab reads a component from the bundles of its
// GitLab-maintained components before it looks at any project, and a hit
// needs no permission. A hit is recorded only when the instance served the
// bundle itself; a miss is one only when the instance's answers prove it.

// bundleQuery is Ci::Catalog::BundledResource.find_bundled_resource. The
// field answers null for a path with no bundle, and for every path while the
// ci_catalog_bundled_components flag is off (its default at the pin),
// although include resolution does not read that flag: see hiddenBundle.
const bundleQuery = `query($serverFqdn: String!, $fullPath: ID!) {
  ciCatalogBundledResource(serverFqdn: $serverFqdn, fullPath: $fullPath) { fullPath }
}`

// bundleVersionsQuery lists a bundle's versions, highest first; name filters
// by semver, a v prefix ignored (BundledResources::Version.by_name). It is
// asked only of a known bundle: the versions field is newer than the resource.
const bundleVersionsQuery = `query($serverFqdn: String!, $fullPath: ID!, $name: String, $after: String) {
  ciCatalogBundledResource(serverFqdn: $serverFqdn, fullPath: $fullPath) {
    versions(name: $name, first: 100, after: $after) {
      nodes { name }
      pageInfo { hasNextPage endCursor }
    }
  }
}`

// maxBundlePages bounds the version pages read from one bundle.
const maxBundlePages = 100

type bundledResource struct {
	Versions struct {
		Nodes    []catalogNode `json:"nodes"`
		PageInfo struct {
			HasNextPage bool   `json:"hasNextPage"`
			EndCursor   string `json:"endCursor"`
		} `json:"pageInfo"`
	} `json:"versions"`
}

func (g *gitLab) bundledResource(ctx context.Context, query string, vars map[string]any) (*bundledResource, error) {
	var out struct {
		Data struct {
			Resource *bundledResource `json:"ciCatalogBundledResource"`
		} `json:"data"`
		Errors []gqlError `json:"errors"`
	}
	if err := g.graphql(ctx, query, vars, &out); err != nil {
		return nil, err
	}
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("GraphQL: %s", out.Errors[0].Message)
	}
	return out.Data.Resource, nil
}

// bundled is InstancePath#fetch_bundled_content: the resolution of a hit, or
// nil. listed reports that the instance shows a bundle for path, so that a
// nil resolution is a certain miss.
func (g *gitLab) bundled(ctx context.Context, path, name, ref string) (res *lock.Resolution, listed bool, err error) {
	vars := map[string]any{"serverFqdn": g.fqdn, "fullPath": path}
	r, err := g.bundledResource(ctx, bundleQuery, vars)
	if r == nil || err != nil {
		return nil, false, err
	}
	latest := latestRef(ref)
	if !latest {
		if _, _, ok := parseSemver(ref); !ok {
			return nil, true, nil // a branch or a SHA names no bundled version
		}
		vars["name"] = ref
	}
	for range maxBundlePages {
		if r, err = g.bundledResource(ctx, bundleVersionsQuery, vars); err != nil {
			return nil, true, err
		}
		if r == nil {
			return nil, true, fmt.Errorf("the bundle of %s is no longer listed", path)
		}
		// Highest first: the first page with a match holds the best one.
		if v := bestVersion(r.Versions.Nodes, ref, latest); v != nil {
			res, err := g.bundle(ctx, path, v.Name, name, ref)
			if res == nil && err == nil {
				err = fmt.Errorf("%s is a GitLab-maintained component bundled with the instance, whose version %s does not serve a component %s; "+
					"GitLab may hold it all the same, so nothing is recorded", path, v.Name, name)
			}
			return res, true, err
		}
		if !r.Versions.PageInfo.HasNextPage {
			return nil, true, nil
		}
		vars["after"] = r.Versions.PageInfo.EndCursor
	}
	return nil, true, fmt.Errorf("the bundle of %s has more than %d pages of versions", path, maxBundlePages)
}

const maintainedQuery = `query($fullPath: ID!) {
  ciCatalogResource(fullPath: $fullPath) { verificationLevel }
  metadata { featureFlags(names: ["ci_catalog_bundled_components"]) { name enabled } }
}`

// hiddenBundle resolves a component of a catalog resource whose bundle the
// instance does not list in GraphQL. GitLab bundles the versions of
// GitLab-maintained resources whatever the ci_catalog_bundled_components
// flag, which hides them from GraphQL while it is off. So for such a
// resource, unless the flag is known to be on, only the REST API can show a
// hit: for one exact version, or, for ~latest and a partial version, through
// listedBundle. version is the catalog's match for ref, "" when none. It
// returns nil, nil when there is no bundle.
//
// A resource of another level is taken as never bundled. That is wrong for one
// that lost the GitLab-maintained level: it keeps its bundles, GitLab reads
// them, and no API shows them, so the catalog's answer is locked instead. The
// owner accepted this as a limit (ADR-0013, amendment of 2026-12-22).
func (g *gitLab) hiddenBundle(ctx context.Context, p *project, path, name, ref, version string) (*lock.Resolution, error) {
	latest := latestRef(ref)
	if _, _, ok := parseSemver(ref); !ok && !latest {
		return nil, nil
	}
	var out struct {
		Data struct {
			Resource *struct {
				Level string `json:"verificationLevel"`
			} `json:"ciCatalogResource"`
			Metadata *struct {
				Flags []struct {
					Enabled bool `json:"enabled"`
				} `json:"featureFlags"`
			} `json:"metadata"`
		} `json:"data"`
		Errors []gqlError `json:"errors"`
	}
	if err := g.graphql(ctx, maintainedQuery, map[string]any{"fullPath": p.Path}, &out); err != nil {
		return nil, err
	}
	if out.Data.Resource == nil {
		if len(out.Errors) > 0 {
			return nil, fmt.Errorf("GraphQL: %s", out.Errors[0].Message)
		}
		return nil, errors.New("GraphQL: the catalog resource is no longer listed")
	}
	m := out.Data.Metadata // null for a user who may not read it
	if out.Data.Resource.Level != "GITLAB_MAINTAINED" || m != nil && len(m.Flags) == 1 && m.Flags[0].Enabled {
		return nil, nil
	}
	unknown := func(why string) (*lock.Resolution, error) {
		return nil, fmt.Errorf("%s is a GitLab-maintained component, which GitLab reads from the instance's bundles when they hold the version; "+
			"%s, so nothing is recorded", path, why)
	}
	if latest {
		return g.listedBundle(ctx, p, path, name, ref, version, unknown)
	}
	if res, err := g.bundle(ctx, path, ref, name, ref); res != nil || err != nil {
		return res, err
	}
	return unknown("the instance does not say which they hold (its ci_catalog_bundled_components feature flag is off or not readable)")
}

// listedBundle resolves ~latest or a partial version of a GitLab-maintained
// component from the instance's REST bundle list (ADR-0013, amendment of
// 2026-12-22). The list omits the bundles of a project that is not public or
// that is addressed by an old path, though GitLab reads them, so the rule
// does not apply there. When the catalog's match is higher than the list's,
// or the list has none, the catalog's version was published before the
// resource was GitLab-maintained, and has no bundle, or has one the list omits
// (it has no digest): the instance does not say which, and unknown refuses.
func (g *gitLab) listedBundle(ctx context.Context, p *project, path, name, ref, version string,
	unknown func(string) (*lock.Resolution, error)) (*lock.Resolution, error) {
	if !strings.EqualFold(p.Path, path) {
		return unknown("the instance lists them only under the project's current path, " + p.Path)
	}
	if p.Visibility != "public" {
		return unknown("the instance does not list those of a project that is not public")
	}
	list, err := g.bundles.read(ctx, g)
	if err != nil {
		return nil, err
	}
	best := bestVersion(list[strings.ToLower(path)], ref, true)
	if best == nil {
		return unknown("the instance lists no bundled version that matches " + ref)
	}
	b, _, _ := parseSemver(best.Name)
	if c, _, ok := parseSemver(version); ok && slices.Compare(b[:], c[:]) < 0 {
		return unknown(fmt.Sprintf("the highest bundled version the instance lists is %s, the catalog has %s, and the instance does not say which GitLab uses", best.Name, version))
	}
	res, err := g.bundle(ctx, path, best.Name, name, ref)
	if res == nil && err == nil {
		return unknown(fmt.Sprintf("the instance lists version %s but does not serve a component %s of it", best.Name, name))
	}
	return res, err
}

// maxBundleListPages bounds the pages of 100 rows read from the bundle list,
// which has no filter by project: GitLab answers 300 list requests a minute
// from one address (supported_rate_limits.rb), so a longer list would end in
// an HTTP 429 anyway.
const maxBundleListPages = 300

// bundleList is the instance's bundle list, read once for all the components
// of a run: the bundled versions by project path, in lower case.
type bundleList struct {
	done     bool
	versions map[string][]catalogNode
	err      error
}

func (l *bundleList) read(ctx context.Context, g *gitLab) (map[string][]catalogNode, error) {
	if !l.done {
		l.versions, l.err = g.listBundles(ctx)
		l.done = true
	}
	return l.versions, l.err
}

// listBundles reads GET /ci/catalog/bundled_components to its last page. Its
// rows are ordered by id, not by project or version, so no page can be left
// out. It reads no feature flag.
func (g *gitLab) listBundles(ctx context.Context) (map[string][]catalogNode, error) {
	versions := map[string][]catalogNode{}
	q := url.Values{"per_page": {"100"}}
	for range maxBundleListPages {
		var rows []struct {
			FQDN   string `json:"server_fqdn"`
			Path   string `json:"full_path"`
			Semver string `json:"semver"`
		}
		next, ok, err := g.apiPage(ctx, "/ci/catalog/bundled_components?"+q.Encode(), &rows)
		switch {
		case errors.Is(err, errForbidden):
			return nil, errors.New("the server refused to list its bundled components (HTTP 403)")
		case err != nil:
			return nil, fmt.Errorf("the list of the instance's bundled components: %w", err)
		case !ok:
			return nil, errors.New("the instance does not serve the list of its bundled components, from which GitLab may read this one")
		}
		for _, r := range rows {
			if strings.EqualFold(r.FQDN, g.fqdn) {
				k := strings.ToLower(r.Path)
				versions[k] = append(versions[k], catalogNode{Name: r.Semver})
			}
		}
		if next == "" {
			return versions, nil
		}
		q.Set("cursor", next)
	}
	return nil, fmt.Errorf("the list of the instance's bundled components does not end within %d pages of 100", maxBundleListPages)
}

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// bundle reads the bundle of one component version through the REST API the
// instance syncs bundles with, and returns nil, nil when it serves none
// (which does not prove there is none: it serves only what anyone may read).
//
// The lock entry holds the component's own file. The bundle's other files,
// which its include: local entries name, were read from the component's
// project at the bundle's SHA; check asks the lock for them there, so each
// must be readable there and the same.
func (g *gitLab) bundle(ctx context.Context, path, semver, name, ref string) (*lock.Resolution, error) {
	q := url.Values{"server_fqdn": {g.fqdn}, "full_path": {path}, "semver": {semver}, "name": {name}}
	var c struct {
		SHA256  string `json:"file_sha256"`
		Content string `json:"content"`
	}
	if ok, err := g.api(ctx, "/ci/catalog/bundled_components/component?"+q.Encode(), &c); !ok {
		if errors.Is(err, errForbidden) {
			err = errors.New("the server refused to show its bundled components (HTTP 403)")
		}
		return nil, err
	}
	var b struct {
		Format    int               `json:"format_version"`
		Name      string            `json:"name"`
		Version   string            `json:"version"`
		SHA       string            `json:"sha"`
		EntryPath string            `json:"entry_path"`
		Files     map[string]string `json:"files"`
	}
	bad := func(why string) (*lock.Resolution, error) {
		return nil, fmt.Errorf("the bundled component %s of %s@%s %s, so nothing is recorded", name, path, semver, why)
	}
	if lock.Digest([]byte(c.Content)) != "sha256:"+c.SHA256 {
		return bad("does not match its digest")
	}
	if err := json.Unmarshal([]byte(c.Content), &b); err != nil || b.Format != 1 {
		return bad("is not in the bundle format of the pinned GitLab")
	}
	entry := []byte(b.Files[b.EntryPath])
	if !fullSHA.MatchString(b.SHA) || source.Blank(entry) {
		return bad("has no commit SHA or no content")
	}
	for _, f := range slices.Sorted(maps.Keys(b.Files)) {
		if f == b.EntryPath {
			continue
		}
		res, err := g.projectFile(ctx, lock.ProjectFile(path, b.SHA, f))
		if err != nil {
			return nil, err
		}
		if res.Outcome != lock.Found || !bytes.Equal(res.Content, []byte(b.Files[f])) {
			return bad(fmt.Sprintf("includes %s, which the project does not show the token's user with the same content at %s", f, b.SHA))
		}
	}
	return &lock.Resolution{Outcome: lock.Found, Content: entry, Resolved: map[string]string{"project": path, "sha": b.SHA,
		"path": b.EntryPath, "name": b.Name, "version": b.Version, "reference": ref, "step": "bundle"}}, nil
}
