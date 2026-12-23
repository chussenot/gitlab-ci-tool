package cli

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// result is one run of Main.
type result struct {
	code   int
	stdout string
	stderr string
}

// runIn runs Main with dir as the working directory.
func runIn(t *testing.T, dir string, args ...string) result {
	t.Helper()
	t.Chdir(dir)
	var out, errb bytes.Buffer
	code := Main(args, nil, &out, &errb, Env{Version: "test"})
	return result{code, out.String(), errb.String()}
}

// testdata is absolute: the tests change the working directory.
var testdata = func() string {
	abs, err := filepath.Abs("testdata")
	if err != nil {
		panic(err)
	}
	return abs
}()

// fixture returns the directory of a fixture tree; "" is testdata itself.
func fixture(name string) string {
	if name == "" {
		return testdata
	}
	return filepath.Join(testdata, "fixtures", name)
}

// goldenCase is one command line run on one fixture; its output is the golden
// file testdata/golden/<name>.golden.
type goldenCase struct {
	name    string
	fixture string
	args    []string
	code    int
}

var goldenCases = []goldenCase{
	// dump
	{"dump-merged", "threefile", []string{"dump"}, 0},
	{"dump-merged-json", "threefile", []string{"dump", "--format", "json"}, 0},
	{"dump-merged-provenance", "threefile", []string{"dump", "--provenance"}, 0},
	{"dump-merged-provenance-json", "threefile", []string{"dump", "--provenance", "--format", "json"}, 0},
	{"dump-loaded", "local-chain", []string{"dump", "--stage", "loaded"}, 0},
	{"dump-included", "local-chain", []string{"dump", "--stage", "included"}, 0},
	{"dump-extended-references", "references", []string{"dump", "--stage", "extended"}, 0},
	{"dump-extended-references-json", "references", []string{"dump", "--stage", "extended", "--format", "json"}, 0},
	{"dump-referenced", "references", []string{"dump", "--stage", "referenced"}, 0},
	{"dump-referenced-provenance", "references", []string{"dump", "--stage", "referenced", "--provenance"}, 0},
	{"dump-merged-references", "references", []string{"dump"}, 0},
	{"dump-merged-failed", "missing-include", []string{"dump"}, 1},
	{"dump-merged-failed-json", "missing-include", []string{"dump", "--format", "json"}, 1},
	{"dump-typed-rewrite", "typed-rewrite", []string{"dump"}, 0},
	{"dump-typed-rewrite-json", "typed-rewrite", []string{"dump", "--format", "json"}, 0},
	{"dump-typed-rewrite-provenance", "typed-rewrite", []string{"dump", "--provenance"}, 0},
	{"dump-typed-rewrite-loaded", "typed-rewrite", []string{"dump", "--stage", "loaded"}, 0},
	{"dump-unsupported", "unsupported-remote", []string{"dump"}, 2},
	{"dump-stage-composed", "threefile", []string{"dump", "--stage", "composed"}, 0},
	{"dump-stage-composed-json", "threefile", []string{"dump", "--stage", "composed", "--format", "json"}, 0},
	{"dump-stage-composed-provenance", "threefile", []string{"dump", "--stage", "composed", "--provenance"}, 0},
	{"dump-stage-composed-invalid", "entry-error", []string{"dump", "--stage", "composed"}, 1},
	{"dump-stage-composed-incomplete", "expression-unsupported", []string{"dump", "--stage", "composed"}, 2},
	{"dump-stage-normalized", "parallel", []string{"dump", "--stage", "normalized"}, 0},
	{"dump-stage-normalized-json", "parallel", []string{"dump", "--stage", "normalized", "--format", "json"}, 0},
	{"dump-stage-normalized-provenance", "parallel", []string{"dump", "--stage", "normalized", "--provenance"}, 0},
	{"dump-stage-normalized-invalid", "matrix-error", []string{"dump", "--stage", "normalized"}, 1},
	{"dump-stage-normalized-incomplete", "expression-unsupported", []string{"dump", "--stage", "normalized"}, 2},
	{"check-matrix-error", "matrix-error", []string{"check"}, 1},
	{"dump-stage-unknown", "threefile", []string{"dump", "--stage", "nope"}, 3},
	{"dump-file-flag", "local-chain", []string{"dump", "-f", "ci/b.yml"}, 0},
	{"dump-file-arg", "local-chain", []string{"dump", "ci/a.yml"}, 0},
	{"dump-dir-flag", "", []string{"dump", "-C", "fixtures/local-chain", "ci/b.yml"}, 0},
	{"includes-dir-flag", "", []string{"includes", "-C", "fixtures/threefile"}, 0},

	// includes
	{"includes-tree", "threefile", []string{"includes"}, 0},
	{"includes-tree-chain", "local-chain", []string{"includes"}, 0},
	{"includes-dot", "local-chain", []string{"includes", "--format", "dot"}, 0},
	{"includes-json", "threefile", []string{"includes", "--format", "json"}, 0},
	{"includes-template", "template-include", []string{"includes"}, 0},
	{"includes-template-json", "template-include", []string{"includes", "--format", "json"}, 0},
	{"includes-unsupported-and-missing", "unsupported-remote", []string{"includes"}, 2},
	{"includes-inputs-json", "include-inputs", []string{"includes", "--format", "json"}, 0},
	{"includes-skipped-by-rule", "include-rules", []string{"includes", "--context", "ctx.json"}, 0},
	{"includes-expanded-location", "include-rules", []string{"includes", "--context", "ctx.json", "--format", "json"}, 0},
	{"includes-no-context", "include-rules", []string{"includes"}, 1},
	{"context-unknown-field", "include-rules", []string{"check", "--context", "bad-ctx.json"}, 3},
	{"context-two-refs", "context-simulate", []string{"check", "--context", "two-refs.json"}, 3},
	{"context-source-not-simulated", "context-simulate", []string{"check", "--context", "source.json"}, 3},
	{"context-tag-with-diff", "context-simulate", []string{"check", "--context", "tag-diff.json"}, 3},
	{"context-unknown-predefined", "context-simulate", []string{"check", "--context", "unknown-predefined.json"}, 3},
	{"context-contradiction", "context-simulate", []string{"check", "--context", "contradiction.json"}, 3},
	{"context-scope-origin", "context-simulate", []string{"check", "--context", "scope-origin.json"}, 3},
	{"check-undecided-include", "context-simulate", []string{"check", "--context", "undecided.json"}, 2},
	{"includes-compare-to", "context-simulate", []string{"includes", "--context", "compare-to.json", "-f", "compare.yml"}, 0},
	{"check-compare-to-not-given", "context-simulate", []string{"check", "--context", "undecided.json", "-f", "compare.yml"}, 2},
	{"check-compare-to-not-given-lint", "context-simulate", []string{"check", "--mode", "lint", "--context", "undecided.json", "-f", "compare.yml"}, 2},
	{"check-compare-to-invalid", "context-simulate", []string{"check", "--context", "gone.json", "-f", "compare.yml"}, 1},
	{"check-trigger-payload", "context-simulate", []string{"check", "--context", "trigger.json", "-f", "payload.yml"}, 2},
	{"check-trigger-payload-given", "context-simulate", []string{"check", "--context", "trigger-given.json", "-f", "payload.yml"}, 1},
	{"check-trigger-payload-push", "context-simulate", []string{"check", "--context", "undecided.json", "-f", "payload.yml"}, 0},
	{"check-invalid-variable-key", "context-simulate", []string{"check", "--context", "invalid-key.json", "-f", "payload.yml"}, 2},
	{"check-invalid-variable-key-lint", "context-simulate", []string{"check", "--mode", "lint", "--context", "invalid-key.json", "-f", "payload.yml"}, 0},
	{"check-repeated-variable-key", "context-simulate", []string{"check", "--context", "repeated-key.json", "-f", "payload.yml"}, 2},
	{"includes-derived-and-files", "context-simulate", []string{"includes", "--context", "files.json", "-f", "shape.yml"}, 2},
	{"explain-context-input", "context-inputs", []string{"explain", "build.image", "--context", "ctx.json"}, 0},
	{"explain-context-input-item", "context-inputs", []string{"explain", "build.tags[1]", "--context", "ctx.json"}, 0},
	{"where-used-context-input", "context-inputs", []string{"where-used", "ctx.json:5", "--context", "ctx.json"}, 0},
	{"check-context-input-type", "context-inputs", []string{"check", "--context", "wrong-type.json"}, 1},
	{"includes-context-input-json", "context-inputs", []string{"includes", "--format", "json", "--context", "ctx.json"}, 0},
	{"includes-context-input-dot", "context-inputs", []string{"includes", "--format", "dot", "--context", "ctx.json"}, 0},
	{"context-missing-file", "include-rules", []string{"check", "--context", "nope.json"}, 3},

	// explain
	{"explain-image", "threefile", []string{"explain", "build.image"}, 0},
	{"explain-image-json", "threefile", []string{"explain", "build.image", "--format", "json"}, 0},
	{"explain-script-item", "threefile", []string{"explain", "build.script[0]"}, 0},
	{"explain-interpolated", "include-inputs", []string{"explain", "job.image"}, 0},
	{"explain-notfound", "threefile", []string{"explain", "build.imag"}, 3},
	{"explain-failed", "missing-include", []string{"explain", "job.script"}, 1},
	{"explain-reference-route", "reference-route", []string{"explain", "viaextends.script"}, 0},
	{"explain-two-routes", "two-routes", []string{"explain", "job.image"}, 0},
	{"explain-nested-reference", "nested-reference", []string{"explain", "job.script"}, 0},
	{"explain-own-rewrite", "own-rewrite", []string{"explain", "a.retry.when"}, 0},
	{"dump-own-rewrite", "own-rewrite", []string{"dump"}, 0},

	// trace
	{"trace-build", "threefile", []string{"trace", "--job", "build"}, 0},
	{"trace-build-json", "threefile", []string{"trace", "--job", "build", "--format", "json"}, 0},
	{"trace-reference", "references", []string{"trace", "--job", "test"}, 0},
	{"trace-reference-route", "reference-route", []string{"trace", "--job", "viaextends"}, 0},
	{"trace-two-routes", "two-routes", []string{"trace", "--job", "job"}, 0},
	{"trace-inherited", "inherited", []string{"trace", "--job", "a"}, 0},
	{"trace-own-rewrite", "own-rewrite", []string{"trace", "--job", "a"}, 0},
	{"trace-unknown-job", "threefile", []string{"trace", "--job", "nope"}, 3},
	{"trace-no-job", "threefile", []string{"trace"}, 3},

	// where-used
	{"where-used-line", "threefile", []string{"where-used", "templates/base.yml:2"}, 0},
	{"where-used-reference-extends", "reference-route", []string{"where-used", ".gitlab-ci.yml:8"}, 0},
	{"where-used-reference-merge", "reference-route", []string{"where-used", ".gitlab-ci.yml:6"}, 0},
	{"where-used-two-routes-merge", "two-routes", []string{"where-used", ".gitlab-ci.yml:4"}, 0},
	{"where-used-two-routes-extends", "two-routes", []string{"where-used", ".gitlab-ci.yml:5"}, 0},
	{"where-used-nested-reference-inner", "nested-reference", []string{"where-used", ".gitlab-ci.yml:4"}, 0},
	{"where-used-nested-reference-extends", "nested-reference", []string{"where-used", ".gitlab-ci.yml:6"}, 0},
	{"where-used-unknown-doc", "threefile", []string{"where-used", "nope.yml"}, 3},

	// check
	{"check-clean", "threefile", []string{"check"}, 0},
	{"check-clean-json", "threefile", []string{"check", "--format", "json"}, 0},
	{"check-entry-error", "entry-error", []string{"check"}, 1},
	{"check-entry-error-json", "entry-error", []string{"check", "--format", "json"}, 1},
	{"check-logical-error", "logical-error", []string{"check"}, 1},
	{"check-expression", "expression-unsupported", []string{"check"}, 2},
	{"check-expression-json", "expression-unsupported", []string{"check", "--format", "json"}, 2},
	{"check-release", "release", []string{"check"}, 0},
	{"check-inputs", "inputs", []string{"check"}, 2},
	{"check-missing-include", "missing-include", []string{"check"}, 1},
	{"check-missing-include-json", "missing-include", []string{"check", "--format", "json"}, 1},
	{"check-typed-rewrite", "typed-rewrite", []string{"check"}, 0},
	{"check-unsupported", "unsupported-remote", []string{"check"}, 2},
	{"check-syntax-error", "syntax-error", []string{"check"}, 1},
	{"check-syntax-error-lint", "syntax-error", []string{"check", "--mode", "lint"}, 1},
	{"check-gitlab-valid", "lint-valid", []string{"check", "--format", "gitlab"}, 0},
	{"check-gitlab-includes", "threefile", []string{"check", "--format", "gitlab"}, 0},
	{"check-gitlab-entry-error", "entry-error", []string{"check", "--format", "gitlab"}, 1},
	{"check-gitlab-failed", "missing-include", []string{"check", "--format", "gitlab"}, 1},
	{"check-gitlab-warnings", "warnings", []string{"check", "--format", "gitlab"}, 0},
	{"check-gitlab-incomplete", "inputs", []string{"check", "--format", "gitlab"}, 2},
	// Design D8: an error after an unsupported point is not in errors.
	{"check-gitlab-uncertain", "unsupported-remote", []string{"check", "--format", "gitlab"}, 2},
	{"check-gitlab-invalid-utf8", "invalid-utf8", []string{"check", "--format", "gitlab"}, 2},

	// usage
	{"missing-entry", "threefile", []string{"check", "ci.yml"}, 3},
	{"unknown-setting", "threefile", []string{"check", "--setting", "no_such_setting=1"}, 3},
	{"bad-setting-value", "threefile", []string{"check", "--setting", "ci_max_includes=zero"}, 3},
	{"unknown-feature-flag", "threefile", []string{"check", "--feature-flag", "no_such_flag=true"}, 3},
	{"bad-feature-flag-value", "threefile", []string{"check", "--feature-flag", "required_pipelines=maybe"}, 3},
	{"bad-mode", "threefile", []string{"check", "--mode", "dry"}, 3},
	{"unknown-command", "threefile", []string{"frobnicate"}, 3},
	{"unknown-flag", "threefile", []string{"dump", "--nope"}, 3},
	{"no-command", "threefile", nil, 3},
	{"simulate", "threefile", []string{"simulate", "--context", "ctx.json"}, 3},

	// diff: its sides are not under fixtures/, which every check --format
	// gitlab test walks.
	{"diff-jobs", "", []string{"diff", "-C", "diff/jobs", "a.yml", "b.yml"}, 0},
	{"diff-jobs-json", "", []string{"diff", "-C", "diff/jobs", "a.yml", "b.yml", "--format", "json"}, 0},
	{"diff-same", "", []string{"diff", "-C", "diff/same", "a.yml", "b.yml"}, 0},
	{"diff-invalid-side", "", []string{"diff", "-C", "diff/jobs", "a.yml", "broken.yml"}, 1},
	{"diff-invalid-side-json", "", []string{"diff", "-C", "diff/jobs", "a.yml", "broken.yml", "--format", "json"}, 1},
	{"diff-missing-entry", "threefile", []string{"diff", "a.yml", "b.yml"}, 3},
	{"diff-one-side", "threefile", []string{"diff", ".gitlab-ci.yml"}, 3},
	{"diff-bad-rev", "threefile", []string{"diff", "--rev", "HEAD"}, 3},
	// lock writes into the fixture: only its usage errors are goldens here;
	// lock_test.go runs it in temporary directories.
	{"lock-offline-network", "threefile", []string{"lock", "--offline", "--allow-network"}, 3},
	{"check-allow-network", "threefile", []string{"check", "--allow-network"}, 3},
	// The lockfile fixtures are not under fixtures/, which every check
	// --format gitlab test walks.
	{"check-lockfile-version", "", []string{"check", "-C", "lockfiles/version"}, 3},
	{"check-lock-stale", "", []string{"check", "-C", "lockfiles/stale"}, 0},
	{"check-lock-stale-locked", "", []string{"check", "-C", "lockfiles/stale", "--locked"}, 2},
	{"check-remote-not-locked", "", []string{"check", "-C", "lockfiles/remote-not-locked"}, 2},
	{"check-lock-digest-mismatch", "", []string{"check", "-C", "lockfiles/lock-digest-mismatch"}, 2},
	{"setting-applied", "local-chain", []string{"check", "--setting", "ci_max_includes=1"}, 1},
	{"version", "threefile", []string{"version"}, 0},
}

func transcript(r result) string {
	return fmt.Sprintf("exit: %d\n--- stdout ---\n%s--- stderr ---\n%s", r.code, r.stdout, r.stderr)
}

func TestGolden(t *testing.T) {
	for _, c := range goldenCases {
		t.Run(c.name, func(t *testing.T) {
			dir := fixture(c.fixture)
			got := runIn(t, dir, c.args...)
			if got.code != c.code {
				t.Errorf("exit code = %d, want %d\n%s", got.code, c.code, transcript(got))
			}
			// Every command is deterministic: a second run gives the same bytes.
			if again := runIn(t, dir, c.args...); again != got {
				t.Errorf("second run differs:\n%s\n---\n%s", transcript(got), transcript(again))
			}
			checkGolden(t, c.name, got)
		})
	}
}

// checkGolden compares got with testdata/golden/<name>.golden, or rewrites
// it under -update.
func checkGolden(t *testing.T, name string, got result) {
	t.Helper()
	golden := filepath.Join(testdata, "golden", name+".golden")
	if *update {
		if err := os.WriteFile(golden, []byte(transcript(got)), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/cli -update)", err)
	}
	if string(want) != transcript(got) {
		t.Errorf("output differs from %s (run with -update to accept):\n--- want\n%s\n--- got\n%s", golden, want, transcript(got))
	}
}

// TestExplainShowsOwnRewrite: explain reads the merged configuration dump
// prints, so a job's own retry:when shows the entry's in-place rewrite and its
// normalize derivation, as an inherited one does (gct-auo.17).
func TestExplainShowsOwnRewrite(t *testing.T) {
	dir := fixture("own-rewrite")
	if got := runIn(t, dir, "dump"); !strings.Contains(got.stdout, "    when:\n    - always\n") {
		t.Fatalf("dump does not wrap retry:when:\n%s", transcript(got))
	}
	got := runIn(t, dir, "explain", "a.retry.when")
	if !strings.HasPrefix(got.stdout, `a.retry.when = ["always"]`) || !strings.Contains(got.stdout, "composed normalize") {
		t.Errorf("explain a.retry.when, want [\"always\"] with a normalize derivation:\n%s", transcript(got))
	}
	got = runIn(t, dir, "trace", "--job", "a")
	for _, want := range []string{`image = {name: "alpine"}`, `services[0] = {name: "pg"}`, "within      a.retry.when: normalize"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("trace --job a lacks %q:\n%s", want, transcript(got))
		}
	}
}

// writeCI returns a directory holding ci as .gitlab-ci.yml.
func writeCI(t *testing.T, ci string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte(ci), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestTraceExpandedJob is the normalization scenario "Trace of an expanded
// job": a job the merged tree does not hold is traced as normalised.
func TestTraceExpandedJob(t *testing.T) {
	dir := writeCI(t, "b:\n  script: x\n  parallel:\n    matrix:\n      - P: [gcp, aws]\n        S: [x]\n")
	got := runIn(t, dir, "trace", "--job", "b: [gcp, x]")
	want := "job b: [gcp, x]\n  expanded    from job b at .gitlab-ci.yml:2:3, instance 1/2, matrix row at .gitlab-ci.yml:5:9, combination P=gcp, S=x\n"
	if got.code != 0 || !strings.HasPrefix(got.stdout, want) {
		t.Errorf("trace --job 'b: [gcp, x]', want exit 0 and\n%s\ngot:\n%s", want, transcript(got))
	}
	if got := runIn(t, dir, "trace", "--job", "b: [azure, x]"); got.code != 3 || !strings.Contains(got.stderr, "no such job: b: [azure, x]") {
		t.Errorf("trace of a job no stage holds:\n%s", transcript(got))
	}
}

// TestExplainBuildAttribute is the builds-parity scenario "Injected when": a
// path the merged tree does not hold is read as JOB.ATTRIBUTE of the builds.
func TestExplainBuildAttribute(t *testing.T) {
	dir := writeCI(t, "a:\n  script: x\n")
	got := runIn(t, dir, "explain", "a.when")
	for _, want := range []string{`a.when = "on_success"`, "normalized inject {implicit when: on_success (lib/gitlab/ci/yaml_processor/result.rb:160)}"} {
		if got.code != 0 || !strings.Contains(got.stdout, want) {
			t.Errorf("explain a.when lacks %q:\n%s", want, transcript(got))
		}
	}
	if got := runIn(t, dir, "explain", "a.nope"); got.code != 3 || !strings.Contains(got.stderr, `path "a.nope" does not exist; nearest existing path: a`) {
		t.Errorf("explain of a path neither tree holds:\n%s", transcript(got))
	}
}
