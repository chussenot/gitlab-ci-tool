// Upstream: lib/gitlab/ci/pipeline/seed/build.rb
// Upstream: lib/gitlab/ci/pipeline/seed/stage.rb
// Upstream: lib/gitlab/ci/build/cache.rb
// Upstream: lib/gitlab/ci/pipeline/seed/build/cache.rb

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
// numbers, commits, slugs, paths, hosts and logins. The others are written by
// people. The lazy ones (vars.Variable.Raw) are not here: GitLab does not look
// for a reference in them.
var plain = regexp.MustCompile(`\A(?:CI_SERVER_\w+|CI_API_\w+|CI_REGISTRY\w*|CI_DEPENDENCY_PROXY_\w+|CI_PAGES_\w+|CI_TEMPLATE_REGISTRY_HOST|GITLAB_FEATURES` +
	`|CI_PROJECT_(?:ID|NAME|PATH|URL|VISIBILITY|REPOSITORY_LANGUAGES|\w+_SLUG|(?:ROOT_)?NAMESPACE|NAMESPACE_ID)` +
	`|CI_PIPELINE_(?:IID|SOURCE|TRIGGERED)|CI_TRIGGER_SHORT_TOKEN|CI_DEFAULT_BRANCH_SLUG` +
	`|CI_COMMIT_(?:\w*SHA|REF_SLUG|REF_PROTECTED)` +
	`|CI_MERGE_REQUEST_(?:\w*ID|REF_PATH|\w*PROJECT_(?:PATH|URL)|\w+_SHA|\w+_PROTECTED|DRAFT|EVENT_TYPE|ASSIGNEES|SQUASH_ON_MERGE|\w+_IS_TRUNCATED)` +
	`|CI_UPSTREAM_\w+|CI_GITLAB_FIPS_MODE|CI_ENVIRONMENT_(?:TIER|ACTION)` +
	`|AUTO_DEVOPS_EXPLICITLY_ENABLED|STAGING_ENABLED|INCREMENTAL_ROLLOUT_\w+|GITLAB_USER_(?:ID|LOGIN))\z`)

// expansion is Seed::Build#variable_expansion_errors, on the variables before
// the rules. A value the context does not give could close a circle, when
// another variable refers to it and people write it.
// shortcut: an unknown text could also take the expansion past 10 MiB, which is
// not reported; to do when a real configuration comes near that limit.
func (s *simulation) expansion(j *job) {
	_, message := j.vars.SortAndExpand()
	// An unknown value refers to nothing here, but for the end of CI_CONFIG_REF_URI.
	known := slices.DeleteFunc(slices.Clone(j.vars), mayExist)
	certain := message
	if message != "" && len(known) < len(j.vars) {
		_, certain = known.SortAndExpand()
	}
	unknown := map[string]string{} // every definition of a name counts in a circle
	for _, v := range j.vars {
		presence := mayExist(v)
		switch {
		case v.Need == "", presence && message == certain: // its value is known, whether it exists is not
		case presence, unknownText(v):
			unknown[v.Key] = v.Need
		}
	}
	open := false
	for _, v := range j.vars {
		for _, name := range v.References() {
			need, ok := unknown[name]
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
	if certain != "" && !open {
		if doubts := namesDepend(j.vars, known, message, certain); len(doubts) > 0 {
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
		if mayExist(v) && len(v.References()) > 0 && message != certain {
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
func unknownText(v vars.Variable) bool {
	return v.Need != "" && !mayExist(v) && !v.Raw && !plain.MatchString(v.Key)
}

// mayExist reports whether v's value is known, but not whether GitLab has it.
func mayExist(v vars.Variable) bool {
	return v.Need == vars.NeedEnvironment || v.Need == vars.NeedRefProtected && v.Source != "predefined"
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
