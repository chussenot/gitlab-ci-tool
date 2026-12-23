// Upstream: lib/gitlab/ci/pipeline/seed/build.rb
// Upstream: lib/gitlab/ci/pipeline/seed/stage.rb
// Upstream: lib/gitlab/ci/build/cache.rb
// Upstream: lib/gitlab/ci/pipeline/seed/build/cache.rb
// Upstream: lib/gitlab/ci/build/context/build.rb
// Upstream: app/models/concerns/has_environment_scope.rb

package simulate

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// maxNeeds is the plan limit ci_needs_size_limit's default.
// shortcut: a constant; a profile setting once someone's instance has another limit.
const maxNeeds = 50

// job is a Job under way.
type job struct {
	Job
	build  *tree.Node // its build attributes
	yaml   []vars.Variable
	vars   vars.Collection
	result rules.JobResult
	// nullName: the expanded name of its environment holds a null byte;
	// mayNullName: it may, for what is known.
	nullName, mayNullName bool
}

func (j *job) failed() bool { return j.result.Decision.Outcome == prov.OutcomeFailed }

// listJobs lists the jobs as Result#stages_attributes does: each stage once,
// with its builds in the order of the configuration.
func (s *simulation) listJobs(stages *tree.Node) {
	byStage := map[string][]*job{}
	for _, b := range s.res.Builds.ItemSlice() {
		j := &job{build: b, Job: Job{Name: textOf(get(b, "name")), Stage: textOf(get(b, "stage"))}}
		for _, d := range b.Derivation().Origins() {
			if pos, ok := d.Pos(); ok {
				j.Pos = pos
				break
			}
		}
		byStage[j.Stage] = append(byStage[j.Stage], j)
	}
	for _, st := range items(stages) {
		name := textOf(st)
		s.jobs = append(s.jobs, byStage[name]...)
		delete(byStage, name)
	}
}

// seed is Seed::Pipeline: which jobs the pipeline has, stage by stage, and the
// errors of those jobs, in order.
func (s *simulation) seed() {
	byName := map[string]*job{}
	for _, j := range s.jobs {
		s.cacheFiles(j)
	}
	for start := 0; start < len(s.jobs); {
		end := start + 1
		for end < len(s.jobs) && s.jobs[end].Stage == s.jobs[start].Stage {
			end++
		}
		s.stage(s.jobs[start:end])
		start = end
	}
	for _, j := range s.jobs {
		byName[j.Name] = j
	}
	for _, j := range s.jobs {
		switch {
		case j.result.Decision.Outcome == prov.OutcomeUndecided:
			s.open(j.result.Err, j.reader(), prov.KeyPath(j.Name))
		case j.failed() && j.Created != nil && !*j.Created:
			var e *rules.ParseError
			errors.As(j.result.Err, &e)
			c := j.result.Decision.Clauses[len(j.result.Decision.Clauses)-1]
			s.problem(diag.RULParse, prov.KeyPath(j.Name, "rules").Index(c.Rule), e.At.Span(), "Failed to parse rule for "+j.Name+": "+e.Message)
		case j.Created != nil && *j.Created && !j.failed():
			s.needs(j, byName)
			s.expansion(j)
			s.nullBytes(j)
		}
		if j.Created != nil && *j.Created && s.tags(j) {
			j.Created, j.FailureReason = nil, ""
		}
	}
	s.environments()
	if s.raises {
		s.errs = nil
	}
	if len(s.errs) == 0 { // else GitLab creates no job
		for _, j := range s.jobs {
			if j.Created != nil && *j.Created && s.crashes(j) {
				j.Created, j.FailureReason = nil, ""
			}
		}
	}
	for _, j := range s.jobs {
		if j.Created != nil && *j.Created {
			s.attributes(j, byName)
		}
	}
}

// environments is HasEnvironmentScope.on_environment on a name that holds a null
// byte. Building the variables of a job reads the group's and the project's by
// scope, whether they have any or not, and nothing rescues the ArgumentError of
// binding that name into the query. GitLab decides on every job first, then
// asks each for its errors, then reads the tags of the jobs created failed.
func (s *simulation) environments() {
	if s.raises { // which error comes first is not checked
		return
	}
	for _, built := range []func(*job) bool{
		(*job).built,
		func(j *job) bool { return j.Created != nil && *j.Created && !j.failed() },
		func(j *job) bool {
			return len(s.errs) == 0 && j.FailureReason != "" && slices.ContainsFunc(items(get(j.build, "tag_list")), func(tag *tree.Node) bool {
				_, refs := vars.ExpandExisting(textOf(tag), nil)
				return len(refs) > 0
			})
		},
	} {
		for _, j := range s.jobs {
			if !built(j) || !j.mayNullName {
				continue
			}
			path, pos := prov.KeyPath(j.Name, "environment"), get(j.build, "environment").Span()
			if !j.nullName {
				s.raises = true
				s.tool("simulate", "whether the name of the environment of the job "+j.Name+" holds a null byte, on which GitLab crashes, is not known: the pipeline is not simulated", path, pos)
				return
			}
			s.crash, s.errs = "ArgumentError: string contains null byte", nil
			s.problem(diag.RULEnvironmentNullByte, path, pos, "the name of the environment of the job "+j.Name+
				" holds a null byte once its variables are expanded: GitLab itself crashes here ("+s.crash+"), and creates no pipeline")
			return
		}
	}
	// An undecided job could be one of them, and GitLab then gives no error.
	s.raises = slices.ContainsFunc(s.jobs, func(j *job) bool { return j.Created == nil && j.mayNullName })
}

// built reports that deciding on j certainly built its variables: an
// expression always does, a glob, a pattern or a ref only when it refers to one.
func (j *job) built() bool {
	return slices.ContainsFunc(j.result.Decision.Clauses, func(c prov.ClauseTrace) bool {
		switch c.Kind {
		case prov.ClauseIf:
			return true
		case prov.ClauseOnly, prov.ClauseExcept:
			return strings.HasPrefix(c.Expr, "variables:")
		}
		return slices.ContainsFunc(c.Vars, func(r prov.VarRead) bool { return !strings.Contains(r.Name, ".") }) // not a field of the context
	})
}

// reader says what of j's rules was undecided.
func (j *job) reader() string { return By(j.Decision) + " of the job " + j.Name }

// stage is Seed::Stage#seeds: the jobs included or, when there is none, the
// jobs whose rules raised, created as failed.
func (s *simulation) stage(jobs []*job) {
	included, undecided := false, false
	for _, j := range jobs {
		switch j.result.Decision.Outcome {
		case prov.OutcomeUndecided:
			undecided = true
		case prov.OutcomeExcluded:
			j.Created = boolPtr(false)
		case prov.OutcomeFailed:
		default:
			included, j.Created = true, boolPtr(true)
		}
	}
	for _, j := range jobs {
		switch {
		case !j.failed():
		case included:
			j.Created = boolPtr(false)
		case !undecided: // else the undecided job decides: nil
			j.Created, j.FailureReason = boolPtr(true), parseFailure
		}
	}
}

func (s *simulation) problem(code diag.Code, path prov.Path, pos prov.Span, message string, related ...diag.Related) {
	s.errs = append(s.errs, problem{message: message, diag: diag.New(code, path, spanPtr(pos)).WithRelated(related...)})
}

// needs is Seed::Build#needs_errors, on the job's own needs. The logical
// checks made sure that each is a job of an earlier stage or of its own.
func (s *simulation) needs(j *job, byName map[string]*job) {
	node := get(j.build, "needs_attributes")
	list := items(node)
	if len(list) > maxNeeds {
		s.problem(diag.RULTooManyNeeds, prov.KeyPath(j.Name, "needs"), node.Span(), fmt.Sprintf(
			"%s: one job can only need %d others, but you have listed %d. See needs keyword documentation for more details", j.Name, maxNeeds, len(list)))
		return
	}
	for i, n := range list {
		if optional, _ := boolOf(get(n, "optional")); optional {
			continue
		}
		name := textOf(get(n, "name"))
		path, pos := prov.KeyPath(j.Name, "needs").Index(i), get(n, "name").Span()
		switch needed := byName[name]; {
		case needed == nil: // the logical checks refuse it
			s.tool("simulate", "the job "+j.Name+" needs "+name+", which is no job of the configuration: the need is not simulated", path, pos)
		case needed.Created == nil: // undecided, as the pipeline is
		case !*needed.Created:
			s.problem(diag.RULNeedMissing, path, pos, "'"+j.Name+"' job needs '"+name+"' job, but '"+name+"' does not exist in the pipeline. "+
				"This might be because of the only, except, or rules keywords. "+
				"To need a job that sometimes does not exist in the pipeline, use needs:optional.", s.why(needed)...)
		case needed.FailureReason != "":
			s.problem(diag.RULNeedUnparsed, path, pos, "'"+j.Name+"' job needs '"+name+"' job, but the rules for '"+name+"' could not be evaluated: "+
				needed.result.Err.Error(), s.why(needed)...)
		}
	}
}

// why is the site of the decision that kept j out of the pipeline.
func (s *simulation) why(j *job) []diag.Related {
	pos := j.Decision.Pos
	if n := len(j.Decision.Clauses); !pos.IsValid() && n > 0 {
		pos = j.Decision.Clauses[n-1].Pos
	}
	if !pos.IsValid() {
		pos = j.Pos
	}
	return []diag.Related{{Label: s.scrub("the job " + j.Name + " is left out: " + By(j.Decision)), Span: pos, Path: prov.KeyPath(j.Name)}}
}

// plain are the predefined variables whose value holds no variable reference:
// numbers, commits, slugs, paths, hosts, logins, and the project's name, whose
// format takes neither `$` nor `%` (lib/gitlab/regex.rb:14). The others are written
// by people. The lazy ones (vars.Variable.Raw) are not here: GitLab does not look
// for a reference in them.
var plain = regexp.MustCompile(`\A(?:CI_SERVER_\w+|CI_API_\w+|CI_REGISTRY\w*|CI_DEPENDENCY_PROXY_\w+|CI_PAGES_\w+|CI_TEMPLATE_REGISTRY_HOST|GITLAB_FEATURES` +
	`|CI_PROJECT_(?:ID|NAME|TITLE|PATH|URL|VISIBILITY|REPOSITORY_LANGUAGES|\w+_SLUG|(?:ROOT_)?NAMESPACE|NAMESPACE_ID)` +
	`|CI_PIPELINE_(?:IID|SOURCE|TRIGGERED)|CI_TRIGGER_SHORT_TOKEN|CI_DEFAULT_BRANCH_SLUG` +
	`|CI_COMMIT_(?:\w*SHA|REF_SLUG|REF_PROTECTED)` +
	`|CI_MERGE_REQUEST_(?:\w*ID|REF_PATH|\w*PROJECT_(?:PATH|URL)|\w+_SHA|\w+_PROTECTED|DRAFT|EVENT_TYPE|ASSIGNEES|SQUASH_ON_MERGE|\w+_IS_TRUNCATED)` +
	`|CI_UPSTREAM_\w+|CI_GITLAB_FIPS_MODE|CI_ENVIRONMENT_(?:TIER|ACTION)` +
	`|AUTO_DEVOPS_EXPLICITLY_ENABLED|STAGING_ENABLED|INCREMENTAL_ROLLOUT_\w+|GITLAB_USER_(?:ID|LOGIN))\z`)

// expansion is Seed::Build#variable_expansion_errors, on the variables before
// the rules. A value the context does not give could close a circle, when
// another variable refers to it and people write it.
// Nor does it say how long a text is: see sizeDepends.
// shortcut: a text no variable refers to closes no circle here, though GitLab
// expands it too: a description could itself hold references that do. Reporting
// it would leave undecided every context without one. For 10 MiB, see holders.
func (s *simulation) expansion(j *job) {
	_, message := j.vars.SortAndExpand()
	// An unknown value refers to nothing here, but for the end of CI_CONFIG_REF_URI.
	known := slices.DeleteFunc(slices.Clone(j.vars), vars.Variable.MayExist)
	certain := message
	if message != "" && len(known) < len(j.vars) {
		_, certain = known.SortAndExpand()
	}
	unknown := map[string]string{} // every definition of a name counts in a circle
	for _, v := range j.vars {
		presence := v.MayExist()
		switch {
		case v.Need == "", presence && message == certain: // its value is known, whether it exists is not
		case presence, unknownText(v):
			unknown[v.Key] = v.Need
		}
	}
	open, scoped := false, j.vars.MayBeScoped()
	for _, v := range j.vars {
		for _, name := range v.References() {
			need, ok := unknown[name]
			if !ok && scoped { // also when another variable of that name wins: every definition counts
				need, ok = vars.NeedScoped, true
			}
			if v.Need == vars.NeedBinary { // it may refer to non-ASCII text
				name, need, ok = v.Key, v.Need, true
			}
			if !ok {
				continue
			}
			open = true
			at := reader{what: "the variable " + v.Key + " of the job " + j.Name + " (the value could refer back to it)", path: prov.KeyPath(j.Name, "variables"), pos: j.Pos}
			if v.Origin != nil {
				if pos, ok := v.Origin.Pos(); ok {
					at.pos = pos
				}
			}
			if need == vars.NeedBinary {
				// shortcut: GitLab raises only where it meets other non-ASCII text;
				// compare the texts once a real configuration needs it.
				s.raises = true
				s.tool("expr", "$"+name+" is a non-ASCII !!binary string: whether the variables of the job "+j.Name+" expand is not checked", at.path, at.pos)
				continue
			}
			s.missing(name, need, at)
		}
	}
	if open {
		return
	}
	_, limitAt, size := strings.Cut(strings.TrimSuffix(certain, "`"), " at variable `")
	var sizes []vars.Variable
	if certain == "" || size {
		sizes = sizeDepends(j.vars, limitAt)
	}
	if certain == "" {
		if len(sizes) == 0 {
			for _, v := range holdersDepend(j.vars) {
				s.missing(v.Key, v.Need, reader{what: fmt.Sprintf("the variables of the job %s (GitLab refuses expanded variables of more than 10 MiB, and this text can hold %d characters of references to them)", j.Name, holds(v)), path: prov.KeyPath(j.Name, "variables"), pos: j.Pos})
			}
		}
		for _, v := range sizes {
			at, _ := j.vars.Get(j.vars.Exceeds(longest))
			pos := originPos(at)
			if !pos.IsValid() {
				pos = j.Pos
			}
			holds := "this variable could take them past it"
			if n := longest(v); n == noBound {
				holds = "no bound on the length of this text is known"
			} else if n > 0 {
				holds = fmt.Sprintf("this text can hold up to %d bytes", n)
			}
			s.missing(v.Key, v.Need, reader{what: "the variable " + at.Key + " of the job " + j.Name + " (GitLab refuses expanded variables of more than 10 MiB, and " + holds + ")", path: prov.KeyPath(j.Name, "variables"), pos: pos})
		}
	} else {
		if doubts := append(namesDepend(j.vars, known, message, certain), sizes...); len(doubts) > 0 {
			text, names, _ := strings.Cut(certain, ": [")
			text, _, _ = strings.Cut(text, " at variable")
			what := "the variable GitLab's error on the job " + j.Name + " names"
			if names != "" {
				what = "the order in which GitLab's error on the job " + j.Name + " names the circle [" + names
			}
			certain = text
			for _, v := range doubts {
				s.missing(v.Key, v.Need, reader{what: what, path: prov.KeyPath(j.Name, "variables"), pos: j.Pos})
			}
		}
		s.problem(diag.RULVariableExpansion, prov.KeyPath(j.Name, "variables"), j.Pos, j.Name+": "+certain)
	}
}

// noBound is the length of a text for which no bound is known: one reference to
// it is enough to pass the limit.
const noBound = 1 << 30

// bounds are the longest texts, in bytes, GitLab accepts for the predefined
// variables in which it follows no reference (plain, and the lazy ones); the
// first pattern that matches counts. A reference to any other text is undecided
// whatever its length. What is not here has no bound in GitLab's code outside
// ee/: CI_COMMIT_AUTHOR (git limits no name), GITLAB_FEATURES,
// CI_PROJECT_REPOSITORY_LANGUAGES (five names, of any length) and
// CI_MERGE_REQUEST_ASSIGNEES (200 names of 255, app/models/concerns/issuable.rb:37,
// but GitLab does not count them on an imported merge request).
var bounds = []struct {
	names *regexp.Regexp
	bytes int
}{
	// Numbers, SHAs, flags, times and words of GitLab's own; the longest are the
	// SHA-256 (64) and the slugs (63, gems/gitlab-utils/lib/gitlab/utils.rb:68).
	{regexp.MustCompile(`\A(?:\w+_(?:ID|IID|SHA|SLUG|PROTECTED|IS_TRUNCATED|TIMESTAMP|TIER|ACTION)|CI_PROJECT_VISIBILITY|CI_PIPELINE_(?:SOURCE|TRIGGERED)|CI_TRIGGER_SHORT_TOKEN` +
		`|CI_MERGE_REQUEST_(?:DRAFT|EVENT_TYPE|SQUASH_ON_MERGE)|CI_GITLAB_FIPS_MODE|CI_KUBERNETES_ACTIVE|CI_DEPLOY_FREEZE|AUTO_DEVOPS_\w+|STAGING_ENABLED|INCREMENTAL_ROLLOUT_\w+)\z`), 64},
	// MAX_COMMIT_MESSAGE_SIZE_IN_BYTES at its highest setting (lib/gitlab/ci/variables/builder/pipeline.rb:11-13).
	{regexp.MustCompile(`\ACI_COMMIT_(?:MESSAGE|TITLE|DESCRIPTION)\z`), 1_000_000},
	// 10 MiB (lib/gitlab/git/tag.rb:13), before the conversion to UTF-8 makes up to three bytes of one.
	{regexp.MustCompile(`\ACI_COMMIT_TAG_MESSAGE\z`), 3 * 10 << 20},
	// Paths of 255 (app/models/route.rb:29-30), alone, four in CI_OPEN_MERGE_REQUESTS
	// (app/models/ci/pipeline.rb:24) or after the instance's address; names of users and,
	// of 255 characters, of projects (app/models/project.rb:688-689); and
	// the 1024 characters of a release (lib/gitlab/ci/variables/builder/release.rb:12).
	// shortcut: GitLab sets no limit on the address, which is in its configuration
	// file. This takes a host name (253 in DNS) and a path that a web server accepts
	// in a request line (8 KiB); to raise if an instance has a longer one.
	{regexp.MustCompile(`\A(?:CI_SERVER_\w+|CI_API_\w+|CI_REGISTRY\w*|CI_DEPENDENCY_PROXY_\w+|CI_PAGES_\w+|CI_TEMPLATE_REGISTRY_HOST|CI_PROJECT_(?:NAME|TITLE|PATH|URL|(?:ROOT_)?NAMESPACE)` +
		`|CI_MERGE_REQUEST_(?:REF_PATH|\w*PROJECT_(?:PATH|URL))|CI_OPEN_MERGE_REQUESTS|GITLAB_USER_LOGIN|CI_COMMIT_USER_LOGIN|CI_RELEASE_DESCRIPTION)\z`), 10_000},
}

// longest is how many bytes the unknown text of v can hold; 0 when v's value is
// known.
func longest(v vars.Variable) int {
	if v.Need == "" || v.Need == vars.NeedBinary || v.Need == vars.NeedHidden || v.MayExist() {
		return 0
	}
	if v.Source == "predefined" {
		for _, b := range bounds {
			if b.names.MatchString(v.Key) {
				return b.bytes
			}
		}
	}
	return noBound
}

// sizeDepends are the variables to know, the longest first, before it is certain
// that the expansion passes GitLab's limit at the variable limitAt, or that it
// does not (""): without them it does so whatever the other texts are.
func sizeDepends(all vars.Collection, limitAt string) []vars.Variable {
	if all.Exceeds(longest) == limitAt {
		return nil
	}
	read := map[string]bool{}
	for _, v := range all {
		for _, name := range v.References() {
			read[name] = true
		}
	}
	var open, out []vars.Variable
	for _, v := range all {
		if v.MayExist() || longest(v) > 0 && read[v.Key] {
			open = append(open, v)
		}
	}
	slices.SortStableFunc(open, func(x, y vars.Variable) int {
		return longest(y) + len(y.Value) - longest(x) - len(x.Value)
	})
	left := slices.Clone(all)
	for _, v := range open {
		if left.Exceeds(longest) == limitAt {
			break
		}
		out = append(out, v)
		left = slices.DeleteFunc(left, func(x vars.Variable) bool { return x.Key == v.Key && x.Need == v.Need })
	}
	return out
}

// holders are the most characters GitLab accepts in the predefined texts whose
// references it expands, each time it creates a job, whether a variable refers to
// them or not (lib/gitlab/ci/variables/collection.rb:133-157; Item#depends_on is
// nil only for a raw item, and always for a lazy one).
// shortcut: a text without a limit in GitLab's code outside ee/ is not here, so
// not counted: one could hold any number of references, and a push never gives
// all of them (CI_DEFAULT_BRANCH, KUBECONFIG).
var holders = map[string]int{
	"CI_PROJECT_DESCRIPTION":       2000,        // app/models/project.rb:108,677
	"CI_PROJECT_TOPICS":            20*255 + 19, // app/models/project.rb:2875, app/models/projects/topic.rb:15
	"CI_CONFIG_PATH":               2 * 255,     // app/models/project.rb:678-682; twice, as CI_CONFIG_REF_URI holds it too (app/models/ci/pipeline.rb:1993-1997)
	"CI_MERGE_REQUEST_TITLE":       255,         // app/models/concerns/issuable.rb:35,83
	"CI_MERGE_REQUEST_DESCRIPTION": 2700,        // app/models/merge_request.rb:40,3543-3549
	"CI_ENVIRONMENT_URL":           255,         // app/models/environment.rb:108-110, of the persisted environment
	"GITLAB_USER_NAME":             255,         // app/models/user.rb:401
	"CI_RELEASE_NAME":              255,         // app/models/release.rb:40
}

// holds is how many characters of references the unknown text of v can hold; 0
// when it is known, GitLab expands none in it, or no limit is known.
func holds(v vars.Variable) int {
	if v.Source != "predefined" || v.Need == vars.NeedBinary || !unknownText(v) {
		return 0
	}
	return holders[v.Key]
}

// holdersDepend are the unknown texts to know, the longest first, before it is
// certain that their own references do not take the expansion past GitLab's
// limit. No variable refers to them, and all without them stays below it.
// shortcut: what they refer to counts for its known part only. Two texts that are
// not given can multiply (a description of $CI_COMMIT_MESSAGE), and counting that
// would leave undecided every context that gives neither.
func holdersDepend(all vars.Collection) []vars.Variable {
	_, size, _ := all.Lengths(longest)
	_, _, lengths := all.Lengths(func(vars.Variable) int { return 0 })
	type holder struct {
		vars.Variable
		bytes int
	}
	var open []holder
	for _, v := range all {
		n := holds(v)
		if n == 0 {
			continue
		}
		most := n // `$$` is kept, and counts
		for name, length := range lengths {
			if v.Key == "CI_PROJECT_TOPICS" && name != strings.ToLower(name) { // GitLab downcases them
				continue
			}
			if len(vars.Variable{Value: "$" + name}.References()) == 1 {
				most = max(most, n*length/(1+len(name)))
			}
		}
		open = append(open, holder{v, most})
		size += most
	}
	slices.SortStableFunc(open, func(x, y holder) int { return y.bytes - x.bytes })
	var out []vars.Variable
	for _, h := range open {
		if size <= vars.MaxExpandedSize {
			break
		}
		out = append(out, h.Variable)
		size -= h.bytes
	}
	return out
}

// namesDepend are the variables that can change which names the error of all
// holds, or their order: TSort (collection/sort.rb) starts at each variable in
// the order of the collection, and follows the references it meets. message is
// the error of all, certain that of known: all without those that may not exist.
// CI_CONFIG_REF_URI is never one: what precedes the ref in it is the server, the
// project's path and CI_CONFIG_PATH (app/models/ci/pipeline.rb:1993-1997), and of
// these only the last, a variable of its own that comes before, can hold a `$`.
func namesDepend(all, known vars.Collection, message, certain string) []vars.Variable {
	var out []vars.Variable
	for _, v := range all {
		if v.MayExist() && len(v.References()) > 0 && message != certain {
			out = append(out, v)
		}
	}
	for i, v := range known {
		// What the variables before the unknown text lead to is settled before it.
		if !unknownText(v) || v.Need == vars.NeedBinary || v.Key == "CI_CONFIG_REF_URI" { // the references of the last two are known
			continue
		}
		if _, before := known.From(i).SortAndExpand(); before != certain {
			out = append(out, v)
		}
	}
	return out
}

// unknownText reports whether v's value is not known and may hold a reference
// that GitLab follows.
// shortcut: a variable of the project named like one of a job (NeedHidden) is
// taken to close no circle and to be short. GitLab checked that for the pipeline
// that was recorded, or it would have had no job; a configuration written since
// could make one with it. Reporting it would leave undecided each use of
// $CI_PROJECT_DIR in a variable, until the user completes the file.
func unknownText(v vars.Variable) bool {
	return v.Need != "" && v.Need != vars.NeedHidden && !v.MayExist() && !v.Raw && !plain.MatchString(v.Key)
}

// nullBytes is Seed::Build#null_byte_errors, on the attributes the job has
// once its rules are applied.
func (s *simulation) nullBytes(j *job) {
	if s.filesCommits(j, get(j.result.Attributes, "cache")) {
		s.raises = true
		return
	}
	var at *tree.Node
	for k, v := range j.result.Attributes.Map().All() {
		switch tree.KeyString(k) {
		case "stage", "only", "except", "rules", "resource_group_key", "job_variables", "root_variables_inheritance": // not attributes of the build
			continue
		case "tag_list":
			for _, tag := range items(v) {
				if out, _ := vars.ExpandExisting(textOf(tag), j.vars); strings.Contains(out, "\x00") {
					at = tag
				}
			}
			continue
		case "cache":
			for _, c := range slices.Concat(items(v), []*tree.Node{v}) {
				if files := get(get(c, "key"), "files"); nullByte(files) != nil {
					s.tool("simulate", "a cache:key:files with a null byte: whether the job "+j.Name+" is refused is not checked", prov.KeyPath(j.Name, "cache"), files.Span())
					return
				}
			}
		}
		if n := nullByte(v); n != nil && at == nil {
			at = n
		}
	}
	pos := j.Pos
	if at != nil {
		pos = at.Span()
	}
	for _, v := range vars.Merge(j.yaml, j.result.Variables) {
		if at == nil && strings.Contains(v.Key+v.Value, "\x00") {
			at = j.build
			if p := originPos(v); p.IsValid() {
				pos = p
			}
		}
	}
	if at != nil {
		s.problem(diag.RULNullByte, prov.KeyPath(j.Name), pos, strings.ReplaceAll(j.Name, "\x00", "")+
			`: contains a null byte. For escape codes, use "\e" or "\\033" instead of "\033".`)
	}
}

// nullByte is contains_null_byte?: the first String of n, or the Hash with the
// key, that holds one; nil when none does.
func nullByte(n *tree.Node) *tree.Node {
	return find(n, func(text string, symbol bool) bool { return !symbol && strings.Contains(text, "\x00") })
}

// notUTF8 is the first text of n, or the value of the key, that is not valid
// UTF-8; nil when none is.
func notUTF8(n *tree.Node) *tree.Node {
	return find(n, func(text string, _ bool) bool { return !utf8.ValidString(text) })
}

func find(n *tree.Node, bad func(text string, symbol bool) bool) *tree.Node {
	switch {
	case n == nil:
	case n.Kind() == tree.KindMap:
		for k, v := range n.Map().All() {
			if bad(tree.KeyString(k), false) {
				return v
			}
			if at := find(v, bad); at != nil {
				return at
			}
		}
	case n.Kind() == tree.KindSeq:
		for _, v := range n.ItemSlice() {
			if at := find(v, bad); at != nil {
				return at
			}
		}
	default:
		if _, symbol := n.Sym(); bad(textOf(n), symbol) {
			return n
		}
	}
	return nil
}

// attributes fills in what a created job has in the pipeline.
func (s *simulation) attributes(j *job, byName map[string]*job) {
	attrs := j.result.Attributes
	if j.FailureReason != "" { // rules_parse_error_attributes
		attrs = j.build
		j.When, j.AllowFailure = &Value{Text: "on_success"}, &Value{Text: "true"}
	} else {
		j.When, j.AllowFailure = value(get(attrs, "when")), value(get(attrs, "allow_failure"))
	}
	j.StartIn = value(get(get(attrs, "options"), "start_in"))
	needs := get(attrs, "needs_attributes")
	// `needs: []` has no needs_attributes (Entry::Needs#value groups nothing);
	// only the scheduling_type says that the job waits for no stage.
	if needs == nil && textOf(get(attrs, "scheduling_type")) != "dag" {
		return
	}
	j.Needs = []Need{}
	for _, n := range items(needs) {
		need := Need{Job: textOf(get(n, "name")), Pos: get(n, "name").Span()}
		need.Artifacts, _ = boolOf(get(n, "artifacts"))
		need.Optional, _ = boolOf(get(n, "optional"))
		if needed := byName[need.Job]; needed != nil {
			need.Created = needed.Created
		} else if need.Optional { // no job of the configuration
			need.Created = boolPtr(false)
		}
		if need.Optional && need.Created != nil && !*need.Created {
			j.Dropped = append(j.Dropped, need)
			continue
		}
		j.Needs = append(j.Needs, need)
	}
}

func boolOf(n *tree.Node) (v, ok bool) {
	if n == nil {
		return false, false
	}
	return n.Bool()
}

func value(n *tree.Node) *Value {
	if n == nil {
		return nil
	}
	return &Value{Text: textOf(n), Pos: n.Span()}
}
