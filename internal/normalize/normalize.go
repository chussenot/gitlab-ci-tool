// Upstream: lib/gitlab/ci/config/normalizer.rb

package normalize

import (
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Error is one error the normaliser records, before GitLab de-duplicates them.
type Error struct {
	// Job is the job whose needs hold the expression, as "#{job_name}" writes
	// it (the original name of an expanded job).
	Job string
	// Message is GitLab's message: "<job> job: '<NAME>' does not exist in
	// matrix configuration".
	Message tree.RubyString
	// At is the needs string that holds the expression.
	At *tree.Node
}

// Result is the outcome of Run.
type Result struct {
	// Jobs is the normalised Config#jobs: the input itself when nothing is
	// expanded, nil when the input is nil.
	Jobs *tree.Node
	// Shared maps a job's needs:job list to the first equal list of an
	// earlier job, which GitLab shares with it (Normalizer#expanded_needs):
	// YamlProcessor checks a shared list once per stage. A list absent from
	// the map is its own; jobs holding the same node share it too.
	Shared map[*tree.Node]*tree.Node
	// Errors are the normaliser's errors in GitLab's order, not
	// de-duplicated.
	Errors []Error
	// Raised is the first value at which Ruby raises, nil when none does: a
	// name that joins a non-ASCII !!binary String and other non-ASCII text.
	// GitLab then has no result, and the rest of this one means nothing.
	Raised *tree.Node
}

// Message is the error GitLab raises (normalizer_errors.join(', ')): the
// distinct messages in order of first occurrence, "" when there is none. ok is
// false where the join raises.
func (r *Result) Message() (joined tree.RubyString, ok bool) {
	var msgs []tree.RubyString
	for _, e := range r.Errors {
		if !slices.Contains(msgs, e.Message) {
			msgs = append(msgs, e.Message)
		}
	}
	return tree.Join(msgs, ", ")
}

// normalizeEntry names the GitLab class in the normalize derivations of this
// stage.
const normalizeEntry = "Config::Normalizer"

type normalizer struct {
	ruby34 bool
	byKey  map[tree.KeyID][]*instance      // parallelized_jobs, by job key
	bySym  map[tree.RubyString][]*instance // parallelized_jobs[name.to_sym]
	memo   map[*tree.Node]*tree.Node       // a needs:job list → its expansion
	canon  map[tree.KeyID]*tree.Node       // @expanded_needs: the first expansion of equal lists
	res    *Result
}

// Run is Normalizer#normalize_jobs (with #errors) on jobs, Config#jobs of a
// configuration whose entry stage reported no error. prof gives the Ruby
// version (Hash#to_s in interpolated needs) and the feature flag
// ci_check_limits_during_job_normalization, under which GitLab normalises
// every job even without parallel; its needs size limit is not checked here.
func Run(jobs *tree.Node, prof gitlabversion.Profile) *Result {
	res := &Result{Jobs: jobs, Shared: map[*tree.Node]*tree.Node{}}
	m := mapOf(jobs)
	if m == nil {
		return res
	}
	nz := &normalizer{
		ruby34: prof.RubyAtLeast("3.4"),
		byKey:  map[tree.KeyID][]*instance{},
		bySym:  map[tree.RubyString][]*instance{},
		memo:   map[*tree.Node]*tree.Node{},
		canon:  map[tree.KeyID]*tree.Node{},
		res:    res,
	}
	for k, v := range m.All() {
		p := get(v, "parallel")
		if !truthy(p) {
			continue
		}
		insts := nz.create(nz.toS(k), p)
		nz.byKey[tree.KeyOf(k)] = insts
		if k.Kind() == tree.KindSym {
			nz.bySym[nz.toS(k)] = insts
		}
	}
	if len(nz.byKey) == 0 && !prof.FeatureFlag("ci_check_limits_during_job_normalization") {
		return res
	}

	b := tree.NewMapBuilder(m.Len())
	for k, v := range m.All() {
		name := nz.toS(k)
		insts, ok := nz.byKey[tree.KeyOf(k)]
		if !ok {
			b.Set(k, nz.normalizeJob(name, v))
			continue
		}
		for _, in := range insts {
			job := nz.expandJob(v, in)
			b.Set(in.name.Sym(tree.Meta{Deriv: job.Derivation()}), nz.normalizeJob(name, job))
		}
	}
	res.Jobs = jobs.WithMap(b.Freeze())
	return res
}

// expandJob is config.deep_merge(job.attributes) for one instance.
func (nz *normalizer) expandJob(job *tree.Node, in *instance) *tree.Node {
	detail := prov.MatrixExpandDetail{Instance: in.index, Total: in.total, Name: in.name.String()}
	for i, k := range in.keys {
		detail.Row = append(detail.Row, prov.MatrixVar{Name: nz.toS(k).String(), Value: nz.toS(value(in.elems[i])).String()})
	}
	expand := func(inputs ...*prov.Derivation) *prov.Derivation {
		return prov.New(prov.Spec{Op: prov.OpMatrixExpand, Stage: prov.StageNormalized, Inputs: inputs, Detail: detail})
	}
	d := expand(job.Derivation(), in.from.Derivation())
	meta := tree.Meta{Deriv: d}
	jm := mapOf(job)
	// key reuses the job's own key node, so a merged key keeps its position.
	key := func(name string) *tree.Node {
		k := tree.NewSym(name, meta)
		if e, ok := jm.Entry(k); ok {
			return e.Key
		}
		return k
	}

	over := tree.NewMapBuilder(4)
	over.Set(key("name"), in.name.Str(meta))
	over.Set(key("instance"), tree.NewInt(int64(in.index), meta))
	if in.row != nil {
		vars := tree.NewMapBuilder(len(in.keys))
		for i, k := range in.keys {
			v := value(in.elems[i])
			if v == nil { // a Hash element without :value (config[:value] is nil)
				v = tree.NewNull(meta)
			}
			vars.Set(k, v.WithDerivation(expand(v.Derivation())))
		}
		over.Set(key("job_variables"), vars.Node(meta))
	}
	total := tree.NewMapBuilder(1)
	total.Set(tree.NewSym("total", meta), tree.NewInt(int64(in.total), meta))
	over.Set(key("parallel"), total.Node(meta))

	root := job.Resolve()
	return tree.DeepMerge(job, over.Node(meta), tree.MergeOptions{
		Stage: prov.StageNormalized,
		Cause: prov.OpMatrixExpand,
		Edge:  -1,
		MapDerivation: func(base, _ *tree.Node) *prov.Derivation {
			if base == root {
				return d
			}
			return expand(base.Derivation(), d)
		},
	})
}

// normalizeJob is Normalizer#normalize_job: name is the original job's.
func (nz *normalizer) normalizeJob(name tree.RubyString, job *tree.Node) *tree.Node {
	m := mapOf(job)
	if m == nil {
		return job
	}
	b := m.Builder()
	changed := false
	needs := get(job, "needs")
	if vars := get(job, "job_variables"); truthy(vars) && truthy(needs) {
		if v := nz.interpolate(name, vars, needs); v != needs {
			needs, changed = v, true
			b.Set(tree.NewSym("needs", tree.Meta{Deriv: v.Derivation()}), v)
		}
	}
	if deps := get(job, "dependencies"); truthy(deps) {
		if v := nz.expandNames(deps); v != deps {
			changed = true
			b.Set(tree.NewSym("dependencies", tree.Meta{Deriv: v.Derivation()}), v)
		}
	}
	if list := get(needs, "job"); truthy(list) {
		if v := nz.expandedNeeds(list); v != list {
			nb := needs.Map().Builder()
			nb.Set(tree.NewSym("job", tree.Meta{Deriv: v.Derivation()}), v)
			changed = true
			b.Set(tree.NewSym("needs", tree.Meta{Deriv: needs.Derivation()}), needs.WithMap(nb.Freeze()))
		}
	}
	if !changed {
		return job
	}
	return job.WithMap(b.Freeze())
}

// expandedNeeds is Normalizer#expanded_needs: equal lists share one expansion.
func (nz *normalizer) expandedNeeds(list *tree.Node) *tree.Node {
	out, ok := nz.memo[list]
	if !ok {
		out = nz.expandNeeds(list)
		nz.memo[list] = out
	}
	id := tree.KeyOf(list)
	if c, ok := nz.canon[id]; !ok {
		nz.canon[id] = out
	} else if c != out {
		nz.res.Shared[out] = c
	}
	return out
}

// expandNeeds is Normalizer#expand_parallelized_needs.
func (nz *normalizer) expandNeeds(list *tree.Node) *tree.Node {
	var items []*tree.Node
	changed := false
	for _, need := range list.ItemSlice() {
		nameNode := get(need, "name")
		all, ok := nz.bySym[nz.toS(nameNode)]
		if !ok || mapOf(need) == nil {
			items = append(items, need)
			continue
		}
		changed = true
		if p, has := need.Map().Get("parallel"); has {
			all = nz.matchedNeeds(nz.toS(nameNode), p, all)
		}
		for _, in := range all {
			b := need.Map().Builder()
			b.Delete(tree.NewSym("parallel", tree.Meta{Deriv: need.Derivation()}))
			b.Set(tree.NewSym("name", tree.Meta{Deriv: need.Derivation()}), in.name.Str(nz.normalized(nameNode, nameNode)))
			items = append(items, tree.NewMap(b.Freeze(), nz.normalized(need, need)))
		}
	}
	if !changed {
		return list
	}
	return tree.NewSeq(items, nz.normalized(list, list))
}

// expandNames is Normalizer#expand_parallelized_job_names.
func (nz *normalizer) expandNames(deps *tree.Node) *tree.Node {
	var items []*tree.Node
	changed := false
	for _, d := range deps.ItemSlice() {
		all, ok := nz.bySym[nz.toS(d)]
		if !ok {
			items = append(items, d)
			continue
		}
		changed = true
		for _, in := range all {
			items = append(items, in.name.Str(nz.normalized(d, d)))
		}
	}
	if !changed {
		return deps
	}
	return tree.NewSeq(items, nz.normalized(deps, deps))
}

// matchedNeeds is Normalizer#matched_parallelized_needs: the jobs a need's
// own parallel:matrix names, resolved against the target's value aliases.
func (nz *normalizer) matchedNeeds(name tree.RubyString, parallel *tree.Node, all []*instance) []*instance {
	needed := nz.create(name, parallel)
	if !slices.ContainsFunc(all, (*instance).aliased) {
		return needed
	}
	var out []*instance
	for _, need := range needed {
		if j := findMatchingJob(need, all); j != nil {
			need = j
		}
		if !slices.ContainsFunc(out, func(o *instance) bool { return o.name == need.name }) {
			out = append(out, need)
		}
	}
	return out
}

// findMatchingJob is Normalizer#find_matching_job: a real value wins over an
// alias.
func findMatchingJob(need *instance, all []*instance) *instance {
	var candidates []*instance
	for _, j := range all {
		if j.row != nil && sameKeys(j, need) {
			candidates = append(candidates, j)
		}
	}
	for _, j := range candidates {
		if j.matches(need, false) {
			return j
		}
	}
	for _, j := range candidates {
		if j.matches(need, true) {
			return j
		}
	}
	return nil
}

func sameKeys(a, b *instance) bool {
	ka, kb := keyIDs(a), keyIDs(b)
	slices.Sort(ka)
	slices.Sort(kb)
	return slices.Equal(ka, kb)
}

func keyIDs(in *instance) []tree.KeyID {
	out := make([]tree.KeyID, len(in.keys))
	for i, k := range in.keys {
		out[i] = tree.KeyOf(k)
	}
	return out
}

// normalized is the meta of a value that replaces from, derived from input.
func (nz *normalizer) normalized(from, input *tree.Node) tree.Meta {
	return tree.Meta{Span: from.Span(), Tag: from.Tag(), Style: from.Style(), Deriv: prov.New(prov.Spec{
		Op: prov.OpNormalize, Stage: prov.StageNormalized,
		Inputs: []*prov.Derivation{input.Derivation()},
		Detail: prov.NormalizeDetail{Entry: normalizeEntry},
	})}
}

// toS is Ruby's to_s under the profile's Ruby.
func (nz *normalizer) toS(n *tree.Node) tree.RubyString { return tree.TextOf(n, nz.ruby34) }

// join is tree.Join for a String built at the value at.
func (nz *normalizer) join(at *tree.Node, sep string, parts ...tree.RubyString) tree.RubyString {
	s, ok := tree.Join(parts, sep)
	if !ok && nz.res.Raised == nil {
		nz.res.Raised = at
	}
	return s
}

func mapOf(n *tree.Node) *tree.Map {
	if n == nil || n.Kind() != tree.KindMap {
		return nil
	}
	return n.Map()
}

// get is hash[:key], nil when n is not a Hash or has no such key.
func get(n *tree.Node, key string) *tree.Node {
	if m := mapOf(n); m != nil {
		v, _ := m.Get(key)
		return v
	}
	return nil
}

// truthy is Ruby truthiness: neither nil nor false.
func truthy(n *tree.Node) bool {
	if n == nil || n.Kind() == tree.KindNull {
		return false
	}
	b, ok := n.Bool()
	return !ok || b
}
