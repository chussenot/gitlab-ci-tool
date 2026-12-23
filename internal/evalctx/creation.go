// Upstream: lib/gitlab/ci/pipeline/chain/build/associations.rb
// Upstream: lib/gitlab/ci/pipeline/build/pipeline_variables_artifact_builder.rb
// Upstream: app/models/ci/pipeline_variable_item.rb

package evalctx

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// variableKey is the format Ci::PipelineVariableItem requires of a key.
var variableKey = regexp.MustCompile(`\A[a-zA-Z0-9_]+\z`)

// rubySpace is what Ruby's String#strip removes.
const rubySpace = "\x00\t\n\v\f\r "

// variablesError is the error Build::Associations ends the pipeline's creation
// with (a config_error) for pipeline variables of these keys, as written; ""
// when it builds them. The number of variables, their sizes and the user's
// permission, which GitLab checks there too, are not facts of a context.
// GitLab sanitizes it on its way to the pipeline, which internal/sanitize does
// (Sanitize), after it masked what a key may hold.
func variablesError(keys []string) string {
	count := map[string]int{}
	var repeated []string
	for _, k := range keys {
		if count[k]++; count[k] == 2 {
			repeated = append(repeated, k)
		}
	}
	if len(repeated) > 0 {
		// `tally` keeps the order of the first occurrences.
		slices.SortFunc(repeated, func(a, b string) int { return slices.Index(keys, a) - slices.Index(keys, b) })
		names := "name"
		if len(repeated) > 1 {
			names = "names"
		}
		return "Duplicate variable " + names + ": " + strings.Join(repeated, ", ")
	}
	for _, k := range keys { // `variables.each(&:validate!)`: the first invalid one raises
		k = strings.Trim(k, rubySpace)
		var why []string
		if rstr.Blank(k) {
			why = append(why, "Key can't be blank")
		}
		if utf8.RuneCountInString(k) > 255 {
			why = append(why, "Key is too long (maximum is 255 characters)")
		}
		if !variableKey.MatchString(k) {
			why = append(why, "Key can contain only letters, digits and '_'.")
		}
		if len(why) > 0 {
			return "Failed to build pipeline variables: Validation failed: " + strings.Join(why, ", ")
		}
	}
	return ""
}

// generated are the pipeline variables Ci::PipelineTriggerService adds from
// the request: the first to every pipeline of the trigger API, the second when
// a feature flag is on and the request has a JSON body
// (app/services/ci/pipeline_trigger_service.rb).
var generated = []string{"TRIGGER_PAYLOAD", "TRIGGER_REQUEST_BODY"}

// sourcesOfTriggerAPI are the sources of the pipelines it creates: pipeline is
// that of a request with a job token.
var sourcesOfTriggerAPI = []string{"trigger", "pipeline"}

// maybeGenerated reports whether name is one the trigger API adds, in a
// pipeline it can have created: source trigger, or pipeline (a job token; the
// other pipelines of that source come from a trigger job), or one not known.
func (c Context) maybeGenerated(name string) bool {
	return c.Pipeline != nil && (c.Pipeline.Source == "" || slices.Contains(sourcesOfTriggerAPI, c.Pipeline.Source)) && slices.Contains(generated, name)
}

// MaskedNotKnown reports whether the project may have a variable of which the
// context does not say whether GitLab masks it: an entry has only a key, or
// HiddenNotKnown.
func (c Context) MaskedNotKnown() bool { return len(c.unknown) > 0 || c.HiddenNotKnown }

// Hidden are the names of GitLab's and the runner's variables that a variable of
// the project may have too, for all the context says: HiddenNotKnown, and no entry
// gives the project's for every environment. One of the group or the instance does
// not settle it, as the project's wins over it. They are those of a job; those of
// an entry that does not say its origin, as rules read the project's before its
// references are replaced; and of configured, the names the configuration sets,
// those that no entry says are GitLab's or not set: the project's wins over the
// configuration's, GitLab's does not.
func (c Context) Hidden(configured ...string) []string {
	if !c.HiddenNotKnown {
		return nil
	}
	names := slices.Concat(secret, jobOnly, everyJob, c.unsettled)
	for _, name := range configured {
		f, _ := c.Derived(name)
		entry := slices.ContainsFunc(c.Variables, func(v Variable) bool { return v.Name == name && v.Origin == "predefined" })
		if configNames[name] && !c.nulls[name] && (f.state == Given || f.state == Unknown && !entry) {
			names = append(names, name)
		}
	}
	return slices.DeleteFunc(names, func(name string) bool {
		return slices.ContainsFunc(c.Variables, func(v Variable) bool {
			return v.Name == name && v.Origin == "project" && (v.Scope == "" || v.Scope == "*")
		})
	})
}

// NotGiven are the variables that may be set and whose values the context does
// not hold: those of an entry with only a key, and the pipeline variables
// GitLab may have added from a request, that no entry gives or says are not set.
func (c Context) NotGiven() []string {
	out := slices.Clone(c.unknown)
	for _, name := range generated {
		if c.maybeGenerated(name) && !c.nulls[name] && !slices.Contains(out, name) &&
			!slices.ContainsFunc(c.Variables, func(v Variable) bool { return v.Name == name && v.Origin == "pipeline" }) {
			out = append(out, name)
		}
	}
	return out
}
