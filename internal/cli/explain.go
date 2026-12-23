package cli

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/explain"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// query is what explain, trace and where-used share: parse the flags, run every
// stage and hand over the final tree.
type query struct {
	c      *config
	format string
	pos    []string // positional arguments after the command's own
	help   bool
}

func parseQuery(inv *invocation, name string, nOwn int, extra func(*flag.FlagSet)) (*query, error) {
	fs := newFlagSet(name)
	c := &config{cmd: name}
	c.register(fs)
	if extra != nil {
		extra(fs)
	}
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return nil, err
	}
	q := &query{c: c, help: help}
	if help {
		return q, nil
	}
	if q.format, err = c.checkFormat([]string{"text", "json"}, nil); err != nil {
		return nil, err
	}
	if len(pos) < nOwn {
		return nil, usagef(name, "missing argument")
	}
	q.pos = pos
	return q, nil
}

// finalTree returns the merged configuration as dump prints it, with the
// entry stage's in-place rewrites (engine.Result.Merged), else the merged
// snapshot, or reports that there is none: the diagnostics are printed and
// the exit code is the engine's.
func finalTree(inv *invocation, s *session, command string) (*tree.Node, int, bool) {
	if root := s.res.Merged(); root != nil {
		return root, 0, true
	}
	if root, ok := s.res.Snapshot(prov.StageMerged); ok && root != nil {
		return root, 0, true
	}
	if s.format == "json" {
		envelope(inv, s, command, nil)
	} else {
		emitDiagnostics(inv, s)
	}
	return nil, exitFor(s), false
}

func runExplain(inv *invocation) (int, error) {
	var whyNot *string
	q, err := parseQuery(inv, "explain", 0, func(fs *flag.FlagSet) { whyNot = fs.String("why-not", "", "job to look for in the pipeline") })
	if err != nil {
		return 0, err
	}
	if q.help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	switch {
	case *whyNot != "" && len(q.pos) > 0:
		return 0, usagef("explain", "--why-not takes no PATH: got %q (-f gives the entry file)", q.pos[0])
	case *whyNot != "":
		return runWhyNot(inv, q, *whyNot)
	case len(q.pos) == 0:
		return 0, usagef("explain", "missing argument")
	}
	s, err := q.c.run(inv, q.pos[1:], prov.StageComposed)
	if err != nil {
		return 0, err
	}
	s.format = q.format
	root, code, ok := finalTree(inv, s, "explain")
	if !ok {
		return code, nil
	}
	e, err := explain.Explain(root, s.graph, q.pos[0])
	if err != nil {
		// Not in the merged tree: JOB.ATTRIBUTE of Result#builds.
		fs, builds := builds(inv, q, q.pos[1:])
		e2, err2 := explain.Explain(builds, s.graph, q.pos[0])
		if err2 != nil {
			return 0, queryError(err)
		}
		s, e = fs, e2
	}
	if q.format == "json" {
		data, err := e.JSON()
		if err != nil {
			return 0, failf("explain: %v", err)
		}
		envelope(inv, s, "explain", data)
		return exitFor(s), nil
	}
	emitDiagnostics(inv, s)
	fmt.Fprint(inv.stdout, e.Text())
	return exitFor(s), nil
}

func runTrace(inv *invocation) (int, error) {
	var job *string
	q, err := parseQuery(inv, "trace", 0, func(fs *flag.FlagSet) { job = fs.String("job", "", "job to trace") })
	if err != nil {
		return 0, err
	}
	if q.help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	if *job == "" {
		return 0, usagef("trace", "trace needs --job NAME")
	}
	s, err := q.c.run(inv, q.pos, prov.StageComposed)
	if err != nil {
		return 0, err
	}
	s.format = q.format
	root, code, ok := finalTree(inv, s, "trace")
	if !ok {
		return code, nil
	}
	t, err := explain.Trace(root, s.graph, *job)
	if err != nil {
		// Not in the merged tree: a job the normaliser generated, which
		// already holds what the entry stage adds.
		fs, _ := builds(inv, q, q.pos)
		var jobs *tree.Node
		if fs != nil && fs.res.Normalized != nil {
			jobs = fs.res.Normalized.Jobs
		}
		t2, err2 := explain.Trace(jobs, s.graph, *job)
		if err2 != nil {
			return 0, queryError(err)
		}
		s, t = fs, t2
	} else {
		t.AddComposed(composedJob(s, *job))
	}
	if q.format == "json" {
		data, err := t.JSON()
		if err != nil {
			return 0, failf("trace: %v", err)
		}
		envelope(inv, s, "trace", data)
		return exitFor(s), nil
	}
	emitDiagnostics(inv, s)
	fmt.Fprint(inv.stdout, t.Text())
	return exitFor(s), nil
}

// builds runs every stage (explain and trace stop at the entry stage, so a
// query the merged tree answers keeps its diagnostics and exit code) and
// returns that session with Result#builds as a map of each build's name to
// its attributes, nil when GitLab's result has no builds.
func builds(inv *invocation, q *query, pos []string) (*session, *tree.Node) {
	s, err := q.c.run(inv, pos, prov.StageNone)
	if err != nil {
		return nil, nil
	}
	s.format = q.format
	if s.res.Builds == nil {
		return s, nil
	}
	b := tree.NewMapBuilder(8)
	for _, build := range s.res.Builds.ItemSlice() {
		if name, ok := build.Get("name"); ok {
			b.Set(name, build)
		}
	}
	return s, b.Node(tree.Meta{Deriv: s.res.Builds.Derivation()})
}

// composedJob returns the job's composed value and the variables it
// receives (keyword.ReceivedVariables), nil when the entry stage did not
// compose it.
func composedJob(s *session, name string) (job, received *tree.Node) {
	comp := s.res.Composed()
	if comp == nil {
		return nil, nil
	}
	jobs, _ := comp.Get("jobs")
	if jobs == nil || jobs.Kind() != tree.KindMap {
		return nil, nil
	}
	job, _ = jobs.Get(name)
	if er := s.res.Entry; er != nil && er.Root != nil {
		if n := er.Root.Child("jobs").Child(name); n != nil {
			received = keyword.ReceivedVariables(er.Root, n)
		}
	}
	return job, received
}

func runWhereUsed(inv *invocation) (int, error) {
	q, err := parseQuery(inv, "where-used", 1, nil)
	if err != nil {
		return 0, err
	}
	if q.help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	s, err := q.c.run(inv, q.pos[1:], prov.StageComposed)
	if err != nil {
		return 0, err
	}
	s.format = q.format
	target, err := whereUsedTarget(s, q.pos[0])
	if err != nil {
		return 0, err
	}
	root, code, ok := finalTree(inv, s, "where-used")
	if !ok {
		return code, nil
	}
	u := explain.WhereUsed(root, s.graph, target)
	if q.format == "json" {
		data, err := u.JSON()
		if err != nil {
			return 0, failf("where-used: %v", err)
		}
		envelope(inv, s, "where-used", data)
		return exitFor(s), nil
	}
	emitDiagnostics(inv, s)
	fmt.Fprint(inv.stdout, u.Text())
	return exitFor(s), nil
}

// whereUsedTarget reads LOCATION: a document name, optionally followed by
// ":LINE".
func whereUsedTarget(s *session, loc string) (explain.Target, error) {
	name, line := loc, int32(0)
	if i := strings.LastIndex(loc, ":"); i > 0 {
		if n, err := strconv.ParseInt(loc[i+1:], 10, 32); err == nil && n > 0 {
			name, line = loc[:i], int32(n)
		}
	}
	// A file whose name holds a masked value is displayed masked; its path
	// still finds it.
	if s.res.Graph != nil {
		if id, ok := s.res.Graph.LocalDoc(name); ok {
			return explain.Target{Doc: id, Line: line}, nil
		}
	}
	var names []string
	for _, d := range s.res.Registry.Docs() {
		if s.names(d.ID) == name || d.Location == name {
			return explain.Target{Doc: d.ID, Line: line}, nil
		}
		names = append(names, s.names(d.ID))
	}
	return explain.Target{}, failf("where-used: no document %q in this configuration (documents: %s)", name, strings.Join(names, ", "))
}

// queryError turns an explain error into a failure that prints as one message.
func queryError(err error) error {
	var nf *explain.NotFoundError
	if errors.As(err, &nf) {
		if nf.Job {
			msg := "no such job: " + nf.Input
			if _, hint, ok := strings.Cut(err.Error(), "; "); ok {
				msg += "; " + hint
			}
			return failf("%s", msg)
		}
		return failf("%s", err.Error())
	}
	return failf("%v", err)
}
