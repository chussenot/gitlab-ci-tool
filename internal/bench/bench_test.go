package bench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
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

// largestTemplate is the largest GitLab template the engine loads: the larger
// Jobs/Dependency-Scanning.v2 starts with a spec: header (not implemented yet).
const largestTemplate = "Jobs-SAST"

func template(tb testing.TB) source.MemFS {
	tb.Helper()
	file := filepath.Join("..", "..", "testdata", "compat", "templates", largestTemplate+".txtar")
	data, err := os.ReadFile(file)
	if err != nil {
		tb.Fatal(err)
	}
	c, err := compat.ParseCase(string(data), compat.Pin{})
	if err != nil {
		tb.Fatal(err)
	}
	fs := source.MemFS{}
	for _, f := range c.Files {
		fs[f.Name] = []byte(f.Data)
	}
	return fs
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
	if !res.Complete || res.Failed() || res.Merged() == nil {
		tb.Fatalf("benchmark input does not run cleanly: complete=%v diags=%v", res.Complete, res.Diags.All())
	}
	return res
}

func BenchmarkEngineRun(b *testing.B) {
	inputs := []struct {
		name string
		fs   source.MemFS
	}{
		{"small", small},
		{"template-" + largestTemplate, template(b)},
		{"synthetic-500", synthetic(500)},
		{"synthetic-1000", synthetic(1000)},
		{"synthetic-2000", synthetic(2000)},
	}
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
