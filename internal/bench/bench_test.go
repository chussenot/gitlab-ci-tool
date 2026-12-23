package bench

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/extends"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/interp"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/reference"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// small is a realistic few-job configuration: a local include, a hidden base,
// extends and a !reference.
var small = source.MemFS{
	".gitlab-ci.yml": []byte(`include: ci/jobs.yml
stages: [build, test, deploy]
.base:
  image: alpine:3.20
  before_script: [echo start]
  variables: {LEVEL: base}
build:
  extends: .base
  stage: build
  script: [make]
test:
  extends: .base
  script:
    - !reference [.base, before_script]
    - make test
`),
	"ci/jobs.yml": []byte(`deploy:
  extends: .base
  stage: deploy
  script: [make deploy]
  variables: {LEVEL: deploy}
`),
}

// autoDevOps includes the largest set of GitLab's templates, from the bundle.
var autoDevOps = source.MemFS{
	".gitlab-ci.yml": []byte("include: [{template: Auto-DevOps.gitlab-ci.yml}]\n"),
}

// matrix200 is one job that parallel:matrix expands to 200, GitLab's limit,
// and a job that needs them all.
func matrix200() source.MemFS {
	list := func(prefix string, n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = fmt.Sprintf("%s-%d", prefix, i)
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	return source.MemFS{".gitlab-ci.yml": fmt.Appendf(nil, `test:
  stage: test
  image: alpine:3.20
  script: [make test]
  variables: {LEVEL: job}
  parallel:
    matrix:
      - OS: %s
        VERSION: %s
report:
  stage: deploy
  needs: [test]
  script: [make report]
`, list("os", 10), list("v", 20))}
}

// workload is an input with a budget: the most time and allocations one
// engine.Run of every stage may take (docs/explanation/testing.md §7.1, which
// TestBudgetsAreDocumented compares with this table).
type workload struct {
	name string
	fs   source.MemFS
	jobs int // Result#builds has as many
	// Measured baselines: baseline-budgets.txt.
	baseMS     float64
	baseAllocs int64
}

// The budget is the baseline times these: time with room for a slower or a
// loaded runner; allocations hardly vary, so their budget is tight.
const (
	timeFactor  = 3
	allocFactor = 1.25
)

func (w workload) budgetMS() float64   { return w.baseMS * timeFactor }
func (w workload) budgetAllocs() int64 { return int64(float64(w.baseAllocs) * allocFactor) }

func workloads() []workload {
	return []workload{
		{"auto-devops", autoDevOps, 64, 40, 240150},
		{"synthetic-1000", synthetic(1000), 1000, 186, 1680860},
		{"matrix-200", matrix200(), 201, 5.4, 48545},
	}
}

// synthetic returns a configuration of n jobs: 20 local include files of n/20
// jobs each, every job extending one of ten hidden `.mid-k` jobs that extend
// `.base` (a three-level chain), every fourth job using !reference.
func synthetic(n int) source.MemFS {
	const files = 20
	fs := source.MemFS{}
	var root strings.Builder
	root.WriteString("include:\n")
	for i := range files {
		fmt.Fprintf(&root, "  - local: ci/part-%02d.yml\n", i)
	}
	root.WriteString("stages: [build, test, deploy]\n")
	root.WriteString(".base:\n  image: alpine:3.20\n  before_script: [echo start]\n  script: [echo base]\n  variables: {LEVEL: base}\n  cache: {key: base, paths: [.cache]}\n")
	for k := range 10 {
		fmt.Fprintf(&root, ".mid-%d:\n  extends: .base\n  tags: [runner-%d]\n  variables: {MID: \"%d\"}\n", k, k, k)
	}
	fs[".gitlab-ci.yml"] = []byte(root.String())
	parts := make([]strings.Builder, files)
	for j := range n {
		b := &parts[j%files]
		fmt.Fprintf(b, "job-%d:\n  extends: .mid-%d\n  stage: test\n  script:\n    - echo %d\n", j, j%10, j)
		if j%4 == 0 {
			b.WriteString("    - !reference [.base, script]\n")
		}
		fmt.Fprintf(b, "  variables:\n    ID: \"%d\"\n", j)
	}
	for i := range parts {
		fs[fmt.Sprintf("ci/part-%02d.yml", i)] = []byte(parts[i].String())
	}
	return fs
}

func run(fs source.MemFS, stop prov.Stage) *engine.Result {
	return engine.Run(context.Background(), engine.Options{Resolver: fs, Stop: stop})
}

func mustRun(tb testing.TB, fs source.MemFS) *engine.Result {
	tb.Helper()
	res := run(fs, prov.StageNone)
	if !res.Complete || res.Failed() || res.Merged() == nil || res.Builds == nil {
		tb.Fatalf("benchmark input does not run cleanly: complete=%v diags=%v", res.Complete, res.Diags.All())
	}
	return res
}

func BenchmarkEngineRun(b *testing.B) {
	inputs := append(workloads(),
		workload{name: "small", fs: small},
		workload{name: "synthetic-500", fs: synthetic(500)},
		workload{name: "synthetic-2000", fs: synthetic(2000)},
	)
	for _, in := range inputs {
		mustRun(b, in.fs)
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				run(in.fs, prov.StageNone)
			}
		})
	}
}

// monorepoDir names a checkout of GitLab, whose own CI configuration
// BenchmarkMonorepo reads: this repository does not hold it.
const monorepoDir = "GITLAB_MONOREPO_DIR"

// BenchmarkMonorepo has no budget: it has no baseline yet. It also runs when
// the result is incomplete, as an include GitLab fetches from a project is not
// locked, but not when an include is missing or the configuration is invalid.
func BenchmarkMonorepo(b *testing.B) {
	dir := os.Getenv(monorepoDir)
	if dir == "" {
		b.Skipf("%s is unset: want the root of a GitLab checkout with .gitlab-ci.yml and .gitlab/ci/", monorepoDir)
	}
	wt, err := source.NewWorktree(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = wt.Close() }()
	opts := engine.Options{Resolver: wt}
	res := engine.Run(context.Background(), opts)
	if res.Merged() == nil || res.ExitCode == diag.ExitInvalid {
		b.Fatalf("%s does not compose: %v", dir, res.Diags.All())
	}
	b.Logf("%d documents, complete: %v", len(res.Registry.Docs()), res.Complete)
	b.ReportAllocs()
	for b.Loop() {
		engine.Run(context.Background(), opts)
	}
}

// BenchmarkStage measures each stage alone (include also loads every file: the
// include stage is what loads them) on the synthetic configuration of
// 500, 1,000 and 2,000 jobs, from the previous stage's snapshot (trees are
// immutable, so a stage can run again on the same input).
func BenchmarkStage(b *testing.B) {
	prof := gitlabversion.DefaultProfile()
	for _, n := range []int{500, 1000, 2000} {
		fs := synthetic(n)
		res := mustRun(b, fs)
		snap := func(s prov.Stage) *tree.Node {
			root, ok := res.Snapshot(s)
			if !ok {
				b.Fatalf("no snapshot for %s", s)
			}
			return root
		}
		docs := res.Registry.Docs()
		name := func(stage string) string { return fmt.Sprintf("%s/jobs-%d", stage, n) }

		b.Run(name("yamlx-load"), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for _, d := range docs {
					if n, ds := interp.LoadFile(d, prof); n == nil {
						b.Fatal(ds)
					}
				}
			}
		})
		b.Run(name("include"), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				run(fs, prov.StageIncluded)
			}
		})
		included, extended, merged := snap(prov.StageIncluded), snap(prov.StageExtended), snap(prov.StageMerged)
		b.Run(name("extends"), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				extends.Resolve(included, prof)
			}
		})
		b.Run(name("reference"), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				reference.Resolve(extended, gitlabversion.Profile{})
			}
		})
		b.Run(name("render-merged-yaml"), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := render.MergedYAML(merged, gitlabversion.Profile{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
