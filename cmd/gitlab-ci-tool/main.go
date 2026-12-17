// Command gitlab-ci-tool parses, validates and explains GitLab CI
// configuration offline, without running a pipeline.
//
// This file is only the process: the commands (check, dump, includes, explain,
// trace, where-used, version) live in internal/cli.
package main

import (
	"io"
	"os"
	"runtime/debug"

	"github.com/chussenot/gitlab-ci-tool/internal/cli"
)

// version is set at link time by the build and release tasks:
//
//	go build -ldflags "-X main.version=v1.2.3" ./cmd/gitlab-ci-tool
//
// When it is left empty, resolveVersion falls back to the module version
// that `go install github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@vX.Y.Z`
// records in the binary.
var version string

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is main without the process: it returns the exit code.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return cli.Main(args, stdin, stdout, stderr, cli.Env{Version: resolveVersion(version, debug.ReadBuildInfo)})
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
