package cli

import (
	"fmt"
	"strings"
)

// compFlag is one flag a shell completes. arg says what follows it: "" for
// nothing (a boolean), "file", "dir", "value" (free text, nothing to offer),
// or the space-separated words it accepts.
type compFlag struct{ name, desc, arg string }

// compCmd is one command a shell completes. arg is its positional argument,
// read as compFlag.arg.
type compCmd struct {
	name, desc string
	flags      []compFlag
	arg        string
}

// completionTable is what the three scripts are generated from. It is written
// by hand, since each command builds its flag set when it runs:
// TestCompletionTable checks it against the commands and the flags they accept.
func completionTable() []compCmd {
	stages := make([]string, len(dumpStages))
	for i, s := range dumpStages {
		stages[i] = s.String()
	}
	// The flags of config.register, with the formats the command accepts.
	shared := func(formats string, extra ...compFlag) []compFlag {
		return append([]compFlag{
			{"C", "repository root", "dir"},
			{"f", "entry file", "file"},
			{"file", "entry file", "file"},
			{"mode", "GitLab entry point to reproduce", "pipeline lint"},
			{"format", "output format", formats},
			{"setting", "override an application setting, NAME=VALUE", "value"},
			{"feature-flag", "override a feature flag, NAME=BOOL", "value"},
			{"context", "evaluation context file", "file"},
			{"injections", "recorded server-side injections file", "file"},
			{"locked", "a stale lockfile is an error", ""},
			{"offline", "use no network, the default", ""},
			{"debug-stages", "print the time and node count of each stage", ""},
		}, extra...)
	}
	return []compCmd{
		{"check", "Print both views of the diagnostics and the verdict", shared("text json gitlab codequality"), "file"},
		{"dump", "Print the configuration after a stage", shared("text json yaml",
			compFlag{"stage", "stage to print", strings.Join(stages, " ")},
			compFlag{"provenance", "annotate every value with its origin", ""}), "file"},
		{"includes", "Print the include graph", shared("tree dot json text"), "file"},
		{"explain", "Explain where one value comes from", shared("text json",
			compFlag{"why-not", "job to look for in the pipeline", "value"}), "file"},
		{"simulate", "Print the pipeline GitLab would create", shared("text json"), "file"},
		{"trace", "Show the derivation of one job", shared("text json",
			compFlag{"job", "job to trace", "value"}), "file"},
		{"where-used", "Show what a source line contributes to", shared("text json"), "file"},
		{"lock", "Pin every external include in the lockfile", shared("text json",
			compFlag{"allow-network", "resolve requests through the network", ""},
			compFlag{"allow-private-network", "allow non-public addresses", ""},
			compFlag{"insecure-http", "call the GitLab server over http", ""},
			compFlag{"update", "resolve every request again", ""},
			compFlag{"token-env", "environment variable holding the GitLab token", "value"}), "file"},
		{"diff", "Compare two composed configurations", shared("text json",
			compFlag{"rev", "two git revisions, A..B", "value"}), "file"},
		{"record-context", "In a CI job, print the context file of its pipeline", []compFlag{
			{"C", "the clone of the job", "dir"},
			{"value", "record the value of a variable", "value"},
			{"masked-value", "record the value of a variable, masked", "value"},
		}, ""},
		{"completion", "Print the completion script of a shell", nil, "bash zsh fish"},
		{"version", "Print the tool and pinned GitLab versions", nil, ""},
		{"help", "Print the usage", nil, ""},
	}
}

// dashed is the flag as the scripts offer it: -C, --format.
func (f compFlag) dashed() string {
	if len(f.name) == 1 {
		return "-" + f.name
	}
	return "--" + f.name
}

func runCompletion(inv *invocation) (int, error) {
	pos, help, err := parse(newFlagSet("completion"), inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	script := map[string]func([]compCmd) string{"bash": bashCompletion, "zsh": zshCompletion, "fish": fishCompletion}
	if len(pos) != 1 || script[pos[0]] == nil {
		return 0, briefUsagef("completion", "completion takes one shell: bash, zsh or fish")
	}
	fmt.Fprint(inv.stdout, script[pos[0]](completionTable()))
	return 0, nil
}

// bashCompletion needs nothing but bash 3: no bash-completion helper.
// shortcut: --flag=value is not completed, only --flag value; upgrade if asked.
func bashCompletion(cmds []compCmd) string {
	reply := func(arg string) string {
		switch arg {
		case "":
			return ""
		case "value":
			return "return"
		case "file":
			return `COMPREPLY=($(compgen -f -- "$cur")); return`
		case "dir":
			return `COMPREPLY=($(compgen -d -- "$cur")); return`
		}
		return fmt.Sprintf(`COMPREPLY=($(compgen -W "%s" -- "$cur")); return`, arg)
	}
	var b strings.Builder
	names := make([]string, len(cmds))
	for i, c := range cmds {
		names[i] = c.name
	}
	fmt.Fprintf(&b, `# bash completion for gitlab-ci-tool
_gitlab_ci_tool() {
    local cur=${COMP_WORDS[COMP_CWORD]} prev=${COMP_WORDS[COMP_CWORD-1]} flags=
    COMPREPLY=()
    if [ "$COMP_CWORD" -eq 1 ]; then
        COMPREPLY=($(compgen -W "%s" -- "$cur")); return
    fi
    case ${COMP_WORDS[1]} in
`, strings.Join(names, " "))
	for _, c := range cmds {
		var dashed []string
		fmt.Fprintf(&b, "    %s)\n        case $prev in\n", c.name)
		for _, f := range c.flags {
			dashed = append(dashed, f.dashed())
			if r := reply(f.arg); r != "" {
				fmt.Fprintf(&b, "        %s) %s;;\n", f.dashed(), r)
			}
		}
		fmt.Fprintf(&b, "        esac\n        flags=\"%s\"\n", strings.Join(dashed, " "))
		fmt.Fprintf(&b, "        case $cur in -*) ;; *) %s;; esac\n        ;;\n", reply(orValue(c.arg)))
	}
	b.WriteString(`    esac
    COMPREPLY=($(compgen -W "$flags" -- "$cur"))
}
complete -o filenames -F _gitlab_ci_tool gitlab-ci-tool
`)
	return b.String()
}

// orValue is arg, or "value" (offer nothing) for a command without argument.
func orValue(arg string) string {
	if arg == "" {
		return "value"
	}
	return arg
}

// zshCompletion works sourced (after compinit) and as a file of $fpath.
func zshCompletion(cmds []compCmd) string {
	action := func(arg string) string {
		switch arg {
		case "value":
			return ""
		case "file":
			return "_files"
		case "dir":
			return "_files -/"
		}
		return "(" + arg + ")"
	}
	var b strings.Builder
	b.WriteString(`#compdef gitlab-ci-tool
compdef _gitlab-ci-tool gitlab-ci-tool

_gitlab-ci-tool() {
  local -a commands
  commands=(
`)
	for _, c := range cmds {
		fmt.Fprintf(&b, "    '%s:%s'\n", c.name, c.desc)
	}
	b.WriteString(`  )
  if (( CURRENT == 2 )); then
    _describe -t commands command commands
    return
  fi
  local cmd=$words[2]
  shift words
  (( CURRENT-- ))
  case $cmd in
`)
	for _, c := range cmds {
		fmt.Fprintf(&b, "  %s)\n    _arguments", c.name)
		for _, f := range c.flags {
			// "*": every flag may be repeated, as the flag package allows.
			spec := fmt.Sprintf("*%s[%s]", f.dashed(), f.desc)
			if f.arg != "" {
				spec += fmt.Sprintf(":%s:%s", f.name, action(f.arg))
			}
			fmt.Fprintf(&b, " \\\n      '%s'", spec)
		}
		if c.arg != "" {
			fmt.Fprintf(&b, " \\\n      '*:argument:%s'", action(c.arg))
		}
		b.WriteString("\n    ;;\n")
	}
	b.WriteString(`  esac
}

# Sourced or evaluated, this only defines the function; from $fpath, it runs.
if [ "$funcstack[1]" = "_gitlab-ci-tool" ]; then
  _gitlab-ci-tool "$@"
fi
`)
	return b.String()
}

func fishCompletion(cmds []compCmd) string {
	var b strings.Builder
	b.WriteString("# fish completion for gitlab-ci-tool\ncomplete -c gitlab-ci-tool -f\n")
	for _, c := range cmds {
		fmt.Fprintf(&b, "complete -c gitlab-ci-tool -n __fish_use_subcommand -a %s -d '%s'\n", c.name, c.desc)
	}
	for _, c := range cmds {
		in := fmt.Sprintf("complete -c gitlab-ci-tool -n '__fish_seen_subcommand_from %s'", c.name)
		for _, f := range c.flags {
			opt := "-l " + f.name
			if len(f.name) == 1 {
				opt = "-s " + f.name
			}
			switch f.arg {
			case "":
			case "value":
				opt += " -x"
			case "file":
				opt += " -r -F"
			case "dir":
				opt += " -x -a '(__fish_complete_directories)'"
			default:
				opt += fmt.Sprintf(" -x -a '%s'", f.arg)
			}
			fmt.Fprintf(&b, "%s %s -d '%s'\n", in, opt, f.desc)
		}
		switch c.arg {
		case "":
		case "file":
			fmt.Fprintf(&b, "%s -F\n", in)
		default:
			fmt.Fprintf(&b, "%s -a '%s'\n", in, c.arg)
		}
	}
	return b.String()
}
