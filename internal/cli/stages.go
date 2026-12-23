package cli

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// stageTimer is --debug-stages: the wall time of each stage that ran.
type stageTimer struct {
	now   func() time.Time
	spent map[prov.Stage]time.Duration
}

func newStageTimer(now func() time.Time) *stageTimer {
	if now == nil {
		now = time.Now
	}
	return &stageTimer{now: now, spent: map[prov.Stage]time.Duration{}}
}

// observe is engine.Options.Observe.
func (t *stageTimer) observe(s prov.Stage) (end func()) {
	start := t.now()
	return func() { t.spent[s] += t.now().Sub(start) }
}

// print writes one line per stage that ran, in stage order. Nodes are the
// values `dump --stage` prints (collections and scalars, not keys), counted
// here so that the count is in no stage's time.
func (t *stageTimer) print(w io.Writer, side string, res *engine.Result) {
	if side != "" {
		side += ": "
	}
	for s := prov.StageLoaded; s <= prov.StageSimulate; s++ {
		d, ran := t.spent[s]
		if !ran {
			continue
		}
		if s == prov.StageIncluded { // it loads the documents
			d -= t.spent[prov.StageLoaded]
		}
		root, _ := res.Snapshot(s)
		if s == prov.StageLogic {
			root = res.Builds
		}
		nodes := "-"
		if root != nil {
			n := 0
			tree.Walk(root, func(prov.Path, *tree.Node) bool { n++; return true })
			nodes = strconv.Itoa(n)
		}
		fmt.Fprintf(w, "%sstage %-10s %10.3f ms %8s nodes\n", side, s, float64(d)/float64(time.Millisecond), nodes)
	}
}
