package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// TestPageUpToDate is the generator output check: the committed page is what
// the registry renders to. `mise run diag-docs-check` makes the same check
// through the binary.
func TestPageUpToDate(t *testing.T) {
	got, err := os.ReadFile("../../" + page)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, render(diag.Mnemonics(), diag.Codes())) {
		t.Fatalf("%s is out of date: run `mise run diag-docs`", page)
	}
}

func TestRenderListsEveryCode(t *testing.T) {
	out := string(render(diag.Mnemonics(), diag.Codes()))
	if !strings.HasPrefix(out, "---\ntitle: ") || !strings.Contains(out, "\naudience: ") {
		t.Error("front matter missing")
	}
	for _, c := range diag.Codes() {
		if !strings.Contains(out, "| `"+string(c.Code)+"` |") {
			t.Errorf("%s missing from the table", c.Code)
		}
	}
	for _, m := range diag.Mnemonics() {
		if !strings.Contains(out, "## `"+m.Name+"`") {
			t.Errorf("family %s has no section", m.Name)
		}
	}
}

func TestRenderSynthetic(t *testing.T) {
	fams := []diag.Mnemonic{{Name: "EXT", Stage: prov.StageExtended, Title: "Extends."}, {Name: "KEY", Stage: prov.StageComposed, Title: "Keys."}}
	codes := []diag.Info{{
		Code: "EXT001", Name: "EXTUnknownBase", Severity: diag.SeverityError, Stage: prov.StageExtended,
		Title: "Unknown", Description: "Desc.", GitLab: "<key>: unknown keys in `extends` (<list>)",
		Upstream: "a.rb:1", Incomplete: true, Retired: true,
	}}
	out := string(render(fams, codes))
	for _, want := range []string{
		"## `EXT`\n\nExtends. Stage: `extended`.\n\n",
		"| `EXT001` | error | Unknown (retired) | `` <key>: unknown keys in `extends` (<list>) `` |\n",
		"- **`EXT001`** (`diag.EXTUnknownBase`): Desc. *Incomplete*: later diagnostics are uncertain. Upstream: `a.rb:1`.\n",
		"## `KEY`\n\nKeys. Stage: `composed`.\n\nNo code is registered yet",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestCodeSpan(t *testing.T) {
	for in, want := range map[string]string{
		"":       "–",
		"a":      "`a`",
		"`x` y":  "`` `x` y ``",
		"a``b`c": "```` a``b`c ````",
	} {
		if got := codeSpan(in); got != want {
			t.Errorf("codeSpan(%q) = %q, want %q", in, got, want)
		}
	}
}
