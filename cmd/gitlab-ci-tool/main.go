// Command gitlab-ci-tool parses, validates and explains GitLab CI
// configuration offline, without running a pipeline.
//
// This is the harness skeleton: it only reports its version and the GitLab version it targets. The commands
// (check, explain, trace, includes, dump, diff) are specified under
// openspec/ and implemented per docs/explanation/implementation-plan.md.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
)

// version is set at link time by the build and release tasks:
//
//	go build -ldflags "-X main.version=v1.2.3" ./cmd/gitlab-ci-tool
//
// When it is left empty, resolveVersion falls back to the module version
// that `go install github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@vX.Y.Z`
// records in the binary.
var version string

const usage = `gitlab-ci-tool: parse, validate and explain GitLab CI configuration offline.

Usage:
  gitlab-ci-tool version    Print the tool and pinned GitLab versions
  gitlab-ci-tool --version  Same as version
  gitlab-ci-tool --help     Print this help
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process: it takes the arguments after the program
// name and returns the exit code, so tests drive it directly.
// Exit codes: 0 success, 2 usage error.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "gitlab-ci-tool %s\ngitlab %s\n",
			resolveVersion(version, debug.ReadBuildInfo), gitlabversion.Current)
		return 0
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "gitlab-ci-tool: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

// resolveVersion prefers the link-time version, then the module version of a
// `go install`ed binary, then "dev" for a plain `go build` or `go run`.
func resolveVersion(linked string, buildInfo func() (*debug.BuildInfo, bool)) string {
	if linked != "" {
		return linked
	}
	if info, ok := buildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
