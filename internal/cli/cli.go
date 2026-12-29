package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
)

// Env is what Main needs from the process besides the arguments and streams.
type Env struct {
	// Version is the tool version printed by `version`.
	Version string
	// Now is the clock of the lockfile's timestamps and of --debug-stages;
	// nil is time.Now.
	Now func() time.Time
	// Transport carries lock --allow-network's HTTP requests (tests); nil is
	// a transport of the standard library's, restricted as the http source
	// requires.
	Transport http.RoundTripper
	// Environ is the environment record-context reads; nil is the process's.
	Environ []string
}

// ExitUsage is the exit code of a usage or internal error.
const ExitUsage = diag.ExitError

const usageText = `gitlab-ci-tool: parse, validate and explain GitLab CI configuration offline.

Usage:
  gitlab-ci-tool <command> [flags] [FILE]

Commands:
  check [FILE]          Print the GitLab view and the extended view of the diagnostics
                        (--format gitlab: the CI Lint API's JSON)
  dump [FILE]           Print the configuration after a stage (--stage, --provenance)
  includes [FILE]       Print the include graph (--format tree|dot|json)
  explain PATH [FILE]   Explain where one value comes from (build.image, build.script[1])
  explain --why-not JOB Say which decision keeps a job out of the pipeline of --context
  simulate [FILE]       Print the pipeline GitLab would create in the context of --context:
                        the jobs it has, those it has not, and which rule decided
  trace --job NAME [FILE]  Show the derivation of one job, key by key
  where-used LOCATION [FILE]  Show what a source line (file.yml or file.yml:LINE) contributes to
  lock [FILE]           Write .gitlab-ci-tool.lock: pin every external include
  diff A B              Compare two composed configurations, job by job, with the
                        origin of each changed value (--rev A..B [FILE]: two git
                        revisions, without the working tree)
  record-context        In a CI job: print the context file of its pipeline, for --context
  completion SHELL      Print the completion script of bash, zsh or fish
  version               Print the tool and pinned GitLab versions
  help                  Print this help

Flags of the configuration commands:
  -C DIR                repository root (default .)
  -f, --file FILE       entry file (default .gitlab-ci.yml); same as the FILE argument
  --mode pipeline|lint  GitLab entry point to reproduce (default pipeline; lint with --format gitlab)
  --format FORMAT       output format; text or json for every command, gitlab or
                        codequality for check
  --setting NAME=VALUE  override an application setting, or the Ruby (ruby=3.4.13) (repeatable)
  --feature-flag NAME=BOOL  override a feature flag (repeatable)
  --context FILE        evaluation context (JSON, schema gitlab-ci-tool/context/v1): the
                        CI variables include locations and include:rules read, the
                        changed paths of rules:changes; without it, none are set.
                        simulate and explain --why-not need it, with a pipeline
  --injections FILE     recorded server-side injections (JSON, schema
                        gitlab-ci-tool/injections/v1): required templates and
                        execution policies, merged as the file says, which is not
                        checked against GitLab
  --locked              a stale lockfile is an error (exit 2), not a warning
  --offline             use no network: the default of every command
  --debug-stages        print the wall time and the node count of each stage to
                        standard error

Flags of lock (no other command uses the network):
  --allow-network       resolve requests not locked over the network
  --allow-private-network  allow loopback, private and link-local addresses
  --insecure-http       call the GitLab server over http://, on a loopback, private or
                        link-local address only; needs both flags above
  --update              resolve every request again
  --token-env NAME      environment variable holding the GitLab token
                        (default GITLAB_TOKEN; never written anywhere)

Flags of record-context (it reads the job's environment, and takes no other flag but -C):
  --value NAME          record the value of a variable that is not predefined (repeatable);
                        without it, only its name is recorded
  --masked-value NAME   the same, marked masked: no command prints the value (repeatable)

Exit codes: 0 no error and complete analysis (check: stages 1-8, valid;
            dump, trace, explain: stages 1-6; lock: every request
            locked; diff: both sides, whether they differ or not;
            simulate: everything decided, created or not),
            1 certain error, 2 incomplete or undecided, 3 usage or internal
            error.
`

// usageError is a mistake in the command line: Main prints the message and the
// usage and exits 3.
type usageError struct {
	msg string
	cmd string // the command whose usage to print; "" for the general usage
	// brief prints usageHint after the message instead of the whole usage:
	// the mistake is a value, not the shape of the command line.
	brief bool
}

// usageHint is what a brief usage error points to.
const usageHint = "Run 'gitlab-ci-tool help' for the usage."

func (e *usageError) Error() string { return e.msg }

// briefUsagef is a usage error that prints its message and usageHint only.
func briefUsagef(cmd, format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...), cmd: cmd, brief: true}
}

func usagef(cmd, format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...), cmd: cmd}
}

// failError is an error that is not about the command line's shape (a missing
// file, a path that does not exist, a stage not implemented): Main prints the
// message alone and exits 3.
type failError struct{ msg string }

func (e *failError) Error() string { return e.msg }

func failf(format string, args ...any) error { return &failError{msg: fmt.Sprintf(format, args...)} }

// invocation is one command's arguments and streams.
type invocation struct {
	ctx    context.Context
	args   []string // after the command name
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	env    Env
	// secrets are the --context's masked values, scrubbed from stdout,
	// stderr and the lockfile.
	secrets *secrets
}

type command struct {
	name string
	run  func(*invocation) (int, error)
}

var commands = []command{
	{"check", runCheck},
	{"dump", runDump},
	{"includes", runIncludes},
	{"explain", runExplain},
	{"simulate", runSimulate},
	{"trace", runTrace},
	{"where-used", runWhereUsed},
	{"lock", runLock},
	{"diff", runDiff},
	{"record-context", runRecordContext},
	{"completion", runCompletion},
	{"version", runVersion},
}

// Main runs the command line args (without the program name) and returns the
// exit code. It reads the working tree and writes only to stdout and stderr.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer, env Env) int {
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	sec := &secrets{}
	outW, errW := &scrubWriter{w: stdout, s: sec}, &scrubWriter{w: stderr, s: sec}
	defer outW.Flush()
	defer errW.Flush()
	stdout, stderr = outW, errW
	code, err := dispatch(&invocation{ctx: context.Background(), stdin: stdin, stdout: stdout, stderr: stderr, env: env, secrets: sec}, args)
	var ue *usageError
	switch {
	case err == nil:
		return code
	case errors.As(err, &ue):
		if ue.brief {
			fmt.Fprintf(stderr, "gitlab-ci-tool: %s\n%s\n", ue.msg, usageHint)
			return ExitUsage
		}
		fmt.Fprintf(stderr, "gitlab-ci-tool: %s\n\n", ue.msg)
		fmt.Fprint(stderr, usageFor(ue.cmd))
		return ExitUsage
	default:
		fmt.Fprintf(stderr, "gitlab-ci-tool: %s\n", err)
		return ExitUsage
	}
}

func dispatch(inv *invocation, args []string) (int, error) {
	if len(args) == 0 {
		return 0, usagef("", "no command given")
	}
	name, rest := args[0], args[1:]
	switch name {
	case "help", "--help", "-h":
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	case "--version", "-v":
		return runVersion(&invocation{ctx: inv.ctx, stdout: inv.stdout, stderr: inv.stderr, env: inv.env, secrets: inv.secrets})
	}
	for _, c := range commands {
		if c.name == name {
			inv.args = rest
			return c.run(inv)
		}
	}
	return 0, usagef("", "unknown command %q", name)
}

// usageFor is the usage printed after a usage error of command cmd (the
// general usage: it lists every command and the shared flags).
func usageFor(_ string) string {
	return usageText
}

func runVersion(inv *invocation) (int, error) {
	if len(inv.args) != 0 {
		return 0, usagef("version", "version takes no argument")
	}
	v := inv.env.Version
	if v == "" {
		v = "dev"
	}
	fmt.Fprintf(inv.stdout, "gitlab-ci-tool %s\ngitlab %s\n", v, gitlabversion.Current)
	return 0, nil
}

// multiFlag is a repeatable string flag.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(s string) error { *m = append(*m, s); return nil }

// newFlagSet returns a flag set that reports errors through the return value of
// parse.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse parses args with fs, accepting flags after positional arguments, and
// returns the positional arguments. flag.ErrHelp is reported as help.
func parse(fs *flag.FlagSet, args []string) (pos []string, help bool, err error) {
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, true, nil
			}
			return nil, false, usagef(fs.Name(), "%v", err)
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, false, nil
		}
		if consumed := len(args) - len(rest); consumed > 0 && args[consumed-1] == "--" {
			return append(pos, rest...), false, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// sortedKeys is for deterministic messages.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
