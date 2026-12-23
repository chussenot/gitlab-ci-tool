package main

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

// The classes of an input the oracle records nothing for.
const (
	classCrash   = "gitlab-crash" // GitLab's own code raised: what a real GitLab answers is its catch-all error
	classRefused = "refused"      // the recorder's limit, or invalid UTF-8: says nothing of GitLab
)

// crashError is GitLab's answer to a pipeline whose configuration code raised, as the tool writes it.
const crashError = "Undefined error (00000000000000000000000000)"

// What the recorder writes around GitLab's own exception (tools/oracle/lib/runner.rb).
const lintCrash = "OracleRunner::CaseError: mode lint has no answer where GitLab crashes: "

var (
	tracked = regexp.MustCompile(`^OracleRunner::CaseError: GitLab reported an exception: #<(.*)>$`)
	doubled = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	// The key of a mapping `!!str` is given, which Psych takes for an instance variable.
	variable = regexp.MustCompile("`@.*' is not allowed as an instance variable name")
	// The oracle's words about an input outside what it models: the place says which.
	unmodelled = regexp.MustCompile(`^(OracleFake::Unmodelled: oracle: (?:remote URL|the case reads the ref|project|component|revision)) .*$`)
)

// judgeRefused is the verdict on an input the oracle refused: the group it belongs to, and what
// the tool answers, which nothing is compared with.
func judgeRefused(archive string, rec recording, pin compat.Pin, engine compat.Engine) (verdict, error) {
	c, err := compat.ParseCase(archive, pin)
	if err != nil {
		return verdict{}, err
	}
	at := rec.frame
	if at == "" {
		at = "an unknown place"
	}
	v := verdict{class: classRefused, mismatches: []string{rec.refused + " at " + at}, gitlab: "none: the oracle refused the input\n"}
	obs, panicked := runEngine(engine, c)
	v.tool = answer(obs)
	does, certain := "does not check it", false
	claim := compat.FieldValid
	if c.Mode == compat.ModeDryRun { // its answer is the pipeline: a valid configuration is only a part of it
		claim = compat.FieldPipeline
	}
	switch {
	case panicked != "":
		v.tool, does, certain = panicked, "panics", true
	case len(obs.Errors) == 1 && obs.Errors[0] == crashError:
		does = "reports a crash"
	case !obs.Unsupported && obs.Implemented.Has(claim):
		does, certain = "answers normally", true
	}
	reason, crashed := rec.refused, rec.frame != "" && !strings.HasPrefix(rec.frame, "tools/oracle/")
	if m := tracked.FindStringSubmatch(reason); m != nil {
		reason = m[1]
	}
	// GitLab reads UTF-8 (Gitlab::Git::Blob#data replaces what is not), the oracle hands it the bytes of the case.
	if !utf8.ValidString(archive) && strings.HasSuffix(reason, "invalid byte sequence in UTF-8") {
		v.signature = classRefused + ": the input is not valid UTF-8"
		return v, nil
	}
	if r, ok := strings.CutPrefix(reason, lintCrash); ok && certain {
		reason = r // the tool gives an answer where there is none
	} else if ok {
		crashed = false // the recorder and the tool both know it
	}
	if crashed {
		v.class = classCrash
	}
	reason = unmodelled.ReplaceAllString(doubled.ReplaceAllString(reason, `"*"`), "$1 *")
	reason = variable.ReplaceAllString(reason, "`@*' is not allowed as an instance variable name")
	// The place keeps its line: two crashes of one file are two groups.
	v.signature = signature(v.class, reason) + " at " + at
	if v.class == classCrash {
		v.signature += "; the tool " + does
	}
	return v, nil
}
