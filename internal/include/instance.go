// Upstream: lib/gitlab/ci/config/external/file/local.rb:98-118

package include

import (
	"fmt"
	"strings"
)

// Instance is the GitLab instance and project identity that GitLab writes into
// include metadata (the `includes` list of CI Lint): the context project and
// SHA of every include, and the blob and raw URLs of local files. It does not
// change what is included or merged.
type Instance struct {
	// URL is the instance's base URL, without a trailing slash.
	URL string
	// ProjectPath is the project's full path ("group/project").
	ProjectPath string
	// SHA is the commit the configuration is read at.
	SHA string
}

// CompatInstance is the identity the compatibility oracle records with: an
// instance at http://localhost (config/gitlab.yml.example), project
// gitlab-ci-tool/compat at a fixed commit. The values are those of
// tools/oracle/lib/fake_project.rb (PROJECT_PATH, SHA) and
// tools/oracle/lib/stubs.rb (INSTANCE_URL), documented in
// docs/how-to/record-compatibility-fixtures.md; this is the one place the
// tool holds them. Options.Instance defaults to it.
var CompatInstance = Instance{
	URL:         "http://localhost",
	ProjectPath: "gitlab-ci-tool/compat",
	SHA:         "0123456789abcdef0123456789abcdef01234567",
}

// BlobURL is project_blob_url(project, File.join(sha, location)).
func (in Instance) BlobURL(location string) string {
	return in.fileURL("blob", in.ProjectPath, in.SHA, location)
}

// RawURL is project_raw_url(project, File.join(sha, location)).
func (in Instance) RawURL(location string) string {
	return in.fileURL("raw", in.ProjectPath, in.SHA, location)
}

// fileURL is project_<route>_url(project, File.join(sha, location)) for a
// project of the instance given by its full path.
func (in Instance) fileURL(route, project, sha, location string) string {
	return fmt.Sprintf("%s/%s/-/%s/%s", in.URL, project, route, escapeURLPath(joinPath(sha, location)))
}

// joinPath is Ruby's File.join of two parts: one separator between them.
func joinPath(a, b string) string {
	return strings.TrimRight(a, "/") + "/" + strings.TrimLeft(b, "/")
}

// escapeURLPath percent-encodes, byte by byte, every character outside the
// set Rails' route helpers leave as is in a glob path segment:
// A-Z a-z 0-9 - . _ ~ ! $ & ' ( ) * + , ; = : @ /.
func escapeURLPath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.IndexByte("-._~!$&'()*+,;=:@/", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}
