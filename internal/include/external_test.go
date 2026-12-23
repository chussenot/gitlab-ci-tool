package include_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// world is a lock source over an external.yaml world (compat's model of
// the oracle's), resolved in memory.
func world(t *testing.T, externalYAML string) runOpt {
	t.Helper()
	src, err := (&compat.Case{External: externalYAML}).ExternalSource()
	if err != nil {
		t.Fatal(err)
	}
	return func(o *include.Options) { o.External = src }
}

// TestNotLocked: with no lock entry, an external include is not followed:
// SRC007 at the include, the result is incomplete and the root lacks it.
func TestNotLocked(t *testing.T) {
	for include, key := range map[string]string{
		"https://example.com/ci.yml":                "remote https://example.com/ci.yml",
		"{project: Group/P, file: /ci.yml}":         "project-file group/p@HEAD:ci.yml",
		"{component: 'gitlab.com/g/p/c@1'}":         "component gitlab.com/g/p/c@1",
		"{project: group/p, ref: v1, file: ci.yml}": "project-file group/p@v1:ci.yml",
	} {
		res := run(t, map[string]string{".gitlab-ci.yml": "include: " + include + "\njob: {script: x}\n"})
		var got []diag.Diagnostic
		for _, d := range res.Diags.All() {
			if d.Code == diag.SRCNotLocked {
				got = append(got, d)
			}
		}
		if len(got) != 1 || !strings.HasPrefix(got[0].Message, key+": not in .gitlab-ci-tool.lock") {
			t.Errorf("%s: SRC007 %v, want one for %s\n%s", include, got, key, dumpDiags(res.Diags))
			continue
		}
		if res.Complete {
			t.Errorf("%s: result complete", include)
		}
		if got := erased(res.Root); got != `{job: {script: "x"}}` {
			t.Errorf("%s: root %s", include, got)
		}
	}
}

// TestRemoteURLTooLong: URI.parse reads a URL of 15,000 characters; one more is
// not requested from the lockfile, and GitLab crashes on it.
func TestRemoteURLTooLong(t *testing.T) {
	for n, want := range map[int]diag.Code{15_000: diag.SRCNotLocked, 15_001: diag.INCRemoteURI} {
		url := "https://example.com/"
		url += strings.Repeat("a", n-len(url)-len(".yml")) + ".yml"
		res := run(t, map[string]string{".gitlab-ci.yml": "include: " + url + "\njob: {script: x}\n"})
		var got []diag.Code
		for _, d := range res.Diags.All() {
			if d.Code == diag.SRCNotLocked || d.Code == diag.INCRemoteURI {
				got = append(got, d.Code)
			}
		}
		if !slices.Equal(got, []diag.Code{want}) || res.Complete != (want == diag.INCRemoteURI) {
			t.Errorf("%d characters: %v, complete %v, want %s", n, got, res.Complete, want)
		}
	}
}

// TestRemoteURLNotParsed: a URL URI.parse refuses is not requested from the
// lockfile either, in both forms of an include. GitLab crashes: pipeline
// creation has its catch-all error alone, the CI Lint no result.
func TestRemoteURLNotParsed(t *testing.T) {
	for _, include := range []string{"https://example.com/my build.yml", "{remote: 'https://example.com/%zz.yml'}", "{remote: ' https://example.com/a.yml'}"} {
		res := run(t, map[string]string{".gitlab-ci.yml": "include: " + include + "\njob: {script: x}\n"})
		if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{"Undefined error (00000000000000000000000000)"}) || res.Root != nil || !res.Complete {
			t.Errorf("%s: GitLab view %q, root %v, complete %v\n%s", include, got, res.Root, res.Complete, dumpDiags(res.Diags))
		}
		res = run(t, map[string]string{".gitlab-ci.yml": "include: " + include + "\njob: {script: x}\n"}, lint)
		all := res.Diags.All()
		if len(all) != 1 || all[0].Code != diag.TOOLUnsupported || all[0].Feature != "include.remote" || res.Complete {
			t.Errorf("%s: lint: complete %v\n%s", include, res.Complete, dumpDiags(res.Diags))
		}
	}
}

// TestExternalErrors: the messages the recordings do not cover.
func TestExternalErrors(t *testing.T) {
	ext := world(t, `
remote:
  https://example.com/nested.yml:
    body: |
      include:
        - component: localhost/g/p/c@main
  https://example.com/a.yml:
    body: "a: {script: x}\n"
  https://example.com/blank.yml:
    body: "\n"
`)
	for include, want := range map[string]string{
		"{artifact: a.yml, job: build}":                                "Including configs from artifacts is only allowed when triggering child pipelines",
		"https://example.com/nested.yml":                               "Unable to use components outside of a project context",
		"https://example.com/blank.yml":                                "Included file `https://example.com/blank.yml` is empty or does not exist!",
		"{remote: 'https://example.com/a.yml', integrity: 'sha256-x'}": "Remote file `https://example.com/a.yml` failed integrity check!",
	} {
		res := run(t, map[string]string{".gitlab-ci.yml": "include: " + include + "\njob: {script: x}\n"}, ext)
		if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: errors %q, want %q\n%s", include, got, want, dumpDiags(res.Diags))
		}
		if !res.Complete {
			t.Errorf("%s: result incomplete\n%s", include, dumpDiags(res.Diags))
		}
	}
}

// TestRemoteOptions: cache: is reported as having no effect; an integrity
// that is not a string is not checked (GitLab raises NoMethodError).
func TestRemoteOptions(t *testing.T) {
	ext := world(t, "remote:\n  https://example.com/a.yml:\n    body: \"a: {script: x}\\n\"\n")
	res := run(t, map[string]string{".gitlab-ci.yml": "include: {remote: 'https://example.com/a.yml', cache: 60}\n"}, ext)
	if !slices.Contains(codes(res.Diags.All()), diag.LINTRemoteCache) || !res.Complete || len(gitlabErrors(res.Diags)) != 0 {
		t.Errorf("cache:\n%s", dumpDiags(res.Diags))
	}
	if got := erased(res.Root); got != `{a: {script: "x"}}` {
		t.Errorf("root %s", got)
	}
	res = run(t, map[string]string{".gitlab-ci.yml": "include: {remote: 'https://example.com/a.yml', integrity: 5}\n"}, ext)
	if res.Complete || !slices.Contains(codes(res.Diags.All()), diag.TOOLUnsupported) {
		t.Errorf("integrity: 5:\n%s", dumpDiags(res.Diags))
	}
}

// TestForeignLocal: a project file's local include reads that project at
// the resolved SHA, and its metadata names that project.
func TestForeignLocal(t *testing.T) {
	ext := world(t, `
projects:
  g/lib:
    refs: {main: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'}
    commits:
      'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa':
        ci.yml: "include: common.yml\nb: {script: x}\n"
        common.yml: "c: {script: x}\n"
`)
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: {project: G/Lib, file: ci.yml}\n",
		"common.yml":     "wrong: {script: x}\n",
	}, ext)
	if !res.Complete || len(gitlabErrors(res.Diags)) != 0 {
		t.Fatalf("%s", dumpDiags(res.Diags))
	}
	if got := erased(res.Root); got != `{c: {script: "x"}, b: {script: "x"}}` {
		t.Errorf("root %s", got)
	}
	incs := res.Graph.Includes()
	if len(incs) != 2 || incs[1].ContextProject != "g/lib" || incs[1].ContextSHA != strings.Repeat("a", 40) ||
		incs[1].Blob != "http://localhost/g/lib/-/blob/"+strings.Repeat("a", 40)+"/common.yml" {
		t.Errorf("includes %+v", incs)
	}
}

// TestProjectExtraDerivations: every node of a project include's metadata,
// written or added by GitLab (the keys, the default ref), has a valid
// derivation.
func TestProjectExtraDerivations(t *testing.T) {
	ext := world(t, `
projects:
  g/lib:
    refs: {HEAD: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', main: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'}
    commits:
      'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa':
        ci.yml: "a: {script: x}\n"
`)
	for _, include := range []string{"{project: g/lib, file: ci.yml}", "{project: g/lib, ref: main, file: ci.yml}"} {
		res := run(t, map[string]string{".gitlab-ci.yml": "include: " + include + "\n"}, ext)
		incs := res.Graph.Includes()
		if len(incs) != 1 || incs[0].Extra == nil || incs[0].Extra.Len() != 2 {
			t.Fatalf("%s: includes %+v\n%s", include, incs, dumpDiags(res.Diags))
		}
		for k, v := range incs[0].Extra.All() {
			for _, n := range []*tree.Node{k, v} {
				if err := n.Derivation().Check(); err != nil {
					t.Errorf("%s: %s: %v", include, k, err)
				}
			}
		}
	}
}

// TestComponentSpecInclude: a component's spec:include is GitLab's certain
// error, with no location prefix. With a masked variable in the address, which
// the fixture format cannot express, the component is not resolved at all (the
// lockfile rule), so the error is not reached and the value is not shown.
func TestComponentSpecInclude(t *testing.T) {
	ext := world(t, `
projects:
  g/lib:
    refs: {main: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'}
    commits:
      'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa':
        templates/build.yml: "spec: {include: }\n---\nb: {script: x}\n"
`)
	files := map[string]string{".gitlab-ci.yml": "include: {component: localhost/g/$NAME/build@main}\njob: {script: x}\n"}
	withName := func(masked bool) runOpt {
		return func(o *include.Options) {
			o.Variables = vars.Collection{{Key: "NAME", Value: "lib", Masked: masked}}
		}
	}

	res := runInterp(t, files, ext, withName(false))
	want := []string{"Component `localhost/g/lib/build@main` cannot use `spec:include`. This keyword is not supported in components"}
	if got := gitlabErrors(res.Diags); !res.Complete || !slices.Equal(got, want) {
		t.Errorf("complete %v, errors %q\n%s", res.Complete, got, dumpDiags(res.Diags))
	}
	d, ok := res.Diags.Fatal()
	if !ok || d.Code != diag.INCComponentSpecInclude || !d.Certain {
		t.Errorf("fatal %+v", d)
	}

	res = runInterp(t, files, ext, withName(true))
	if out := dumpDiags(res.Diags); res.Complete || !strings.Contains(out, "masked variable NAME") || strings.Contains(out, "g/lib") {
		t.Errorf("masked: complete %v\n%s", res.Complete, out)
	}
}

// TestComponentDataPositions: a component context value is a parse of the
// lockfile, at the place it is written, or, when the entry is in no file yet
// (lock) or its text is not where the value came from (a field name in another
// case, which encoding/json reads), of the entry as lock writes it. The
// lockfile is a document of the run, once, only when a header reads it.
func TestComponentDataPositions(t *testing.T) {
	const comp = "spec:\n  component: [name, version, sha]\n---\nj%s:\n  script: $[[ component.%s ]]\n"
	src, err := (&compat.Case{External: "projects:\n  g/p:\n    refs: {main: '" + strings.Repeat("a", 40) + "'}\n    commits:\n      '" + strings.Repeat("a", 40) + "':\n" +
		"        templates/a.yml: " + strconv.Quote(fmt.Sprintf(comp, "a", "name")) + "\n" +
		"        templates/b.yml: " + strconv.Quote(fmt.Sprintf(comp, "b", "version")) + "\n" +
		"        templates/c.yml: 'jc: {script: c}'\n"}).ExternalSource()
	if err != nil {
		t.Fatal(err)
	}
	ci := func(names ...string) map[string]string {
		text := "include:\n"
		for _, n := range names {
			text += "  - component: localhost/g/p/" + n + "@main\n"
		}
		return map[string]string{".gitlab-ci.yml": text}
	}
	from := func(s lock.Source) runOpt { return func(o *include.Options) { o.External = s } }
	fresh := runInterp(t, ci("a", "b", "c"), from(src))

	sess := src.(*lock.Session)
	written := sess.File(lock.File{Tool: "t", GeneratedAt: "1970-01-01T00:00:00Z",
		GitLab: lock.GitLab{Version: "19.7.0", Edition: "ee", Commit: strings.Repeat("e", 40)}}, false)
	read := func(text string) lock.Source {
		dir := t.TempDir()
		if _, err := lock.Write(dir, written, nil, sess.Objects()); err != nil {
			t.Fatal(err)
		}
		f, err := lock.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return lock.NewReader(dir, f, false)
	}
	text := string(written.Marshal())
	// An entry as lock writes it is not the file on disk: its document says so.
	alone := func(display string) bool {
		return strings.HasPrefix(display, "lock entry \"component ") && strings.HasSuffix(display, "\" as lock writes it")
	}
	for name, tc := range map[string]struct {
		res          *include.Result
		files, alone int // the documents: the lockfile on disk, an entry as lock writes it
		onDisk       bool
	}{
		"fresh":      {fresh, 0, 2, false},
		"read":       {runInterp(t, ci("a", "b", "c"), from(read(text))), 1, 0, true},
		"other case": {runInterp(t, ci("a", "b", "c"), from(read(strings.ReplaceAll(text, `"resolved":`, `"Resolved":`)))), 1, 2, false},
		"not read":   {runInterp(t, ci("c"), from(read(text))), 0, 0, false},
	} {
		files, entries := 0, 0
		for _, d := range tc.res.Graph.Docs {
			switch {
			case d.Display == lock.FileName:
				files++
			case alone(d.Display):
				entries++
			}
		}
		if files != tc.files || entries != tc.alone {
			t.Errorf("%s: %d lockfile and %d entry documents, want %d and %d", name, files, entries, tc.files, tc.alone)
		}
		for job, want := range map[string]string{"ja": `"a"`, "jb": `""`} {
			if tc.files+tc.alone == 0 {
				continue
			}
			j, ok := tc.res.Root.Map().Get(job)
			if !ok {
				t.Fatalf("%s: no job %s\n%s", name, job, dumpDiags(tc.res.Diags))
			}
			script, _ := j.Map().Get("script")
			found := false
			for _, o := range script.Derivation().Origins() {
				if err := o.Check(); err != nil {
					t.Errorf("%s: %s: %v", name, job, err)
				}
				sp, _ := o.Pos()
				if d := tc.res.Graph.Docs[sp.Doc()]; d.Display == lock.FileName || alone(d.Display) {
					found = true
					if (d.Display == lock.FileName) != tc.onDisk {
						t.Errorf("%s: %s is positioned in %s", name, job, d.Display)
					}
					if got := string(d.Bytes[sp.Start.Offset:sp.End.Offset]); got != want {
						t.Errorf("%s: %s is written %s, want %s", name, job, got, want)
					}
				}
			}
			if !found {
				t.Errorf("%s: %s has no origin in the lockfile", name, job)
			}
		}
	}
}

// TestRemoteFetchTimeout: the tenth refused URL passes GitLab's time limit,
// in an include: list and in a spec:include, and no later include is read.
func TestRemoteFetchTimeout(t *testing.T) {
	const timeout = "Request timed out when fetching configuration files."
	list := func(n int) string {
		return "[" + strings.Repeat("'ssh://example.com/x.yml', ", n) + "missing.yml]"
	}
	for name, entry := range map[string]func(n int) string{
		"include":      func(n int) string { return "include: " + list(n) + "\njob: {script: x}\n" },
		"spec:include": func(n int) string { return "spec: {include: " + list(n) + "}\n---\njob: {script: x}\n" },
	} {
		for _, n := range []int{9, 12} {
			for _, opts := range [][]runOpt{nil, {lint}} {
				res := runInterp(t, map[string]string{".gitlab-ci.yml": entry(n)}, opts...)
				got := gitlabErrors(res.Diags)
				if timedOut := slices.Contains(got, timeout); timedOut != (n > 9) || n > 9 && (got[0] != timeout || res.Root != nil) {
					t.Errorf("%s, %d, lint %t: errors %q, root %v\n%s", name, n, opts != nil, got, res.Root, dumpDiags(res.Diags))
				}
			}
		}
	}
	// The flag makes the limit 90 seconds: the thirtieth URL passes it.
	flag := func(o *include.Options) {
		o.Profile = gitlabversion.DefaultProfile().WithFeatureFlag("ci_config_fetch_timeout_override", true)
	}
	for _, n := range []int{10, 29, 30} {
		res := runInterp(t, map[string]string{".gitlab-ci.yml": "include: " + list(n) + "\njob: {script: x}\n"}, flag)
		if got := gitlabErrors(res.Diags); slices.Contains(got, timeout) != (n > 29) {
			t.Errorf("flag on, %d: errors %q", n, got)
		}
	}
	// A nested list that fails stops GitLab before it waits on the tenth URL
	// (testdata/compat/include-forms/remote-url-ssh-nested-first).
	res := runInterp(t, map[string]string{
		".gitlab-ci.yml": "include: [more.yml, " + strings.Repeat("'ssh://example.com/x.yml', ", 6) + "]\njob: {script: x}\n",
		"more.yml":       "include: [" + strings.Repeat("'git://example.com/x.yml', ", 4) + "]\n",
	})
	if got := gitlabErrors(res.Diags); len(got) != 1 || !strings.Contains(got[0], "git://example.com/x.yml") || strings.Contains(dumpDiags(res.Diags), "INC028") {
		t.Errorf("nested list first: errors %q\n%s", got, dumpDiags(res.Diags))
	}
}
