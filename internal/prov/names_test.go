package prov

import (
	"encoding/json"
	"slices"
	"testing"
)

// The names below are a contract: CLI flags (dump --stage), JSON output and
// documentation use them. A failure here means a rename, which is a breaking
// change: update the golden list only on purpose.

var goldenStages = []string{
	"loaded", "included", "extended", "referenced", "merged", "injected",
	"composed", "normalized", "logic", "simulate",
}

var goldenOps = []string{
	"parse", "coerce", "alias", "yaml-merge", "duplicate-key", "interpolate",
	"input-default", "include-merge", "override", "extends", "reference",
	"flatten", "inject", "default", "inherit-variables", "normalize",
	"matrix-expand", "policy-inject",
}

func TestStageNames(t *testing.T) {
	var got []string
	for i, s := range Stages() {
		got = append(got, s.String())
		if !s.IsValid() {
			t.Errorf("%s invalid", s)
		}
		if p, err := ParseStage(s.String()); err != nil || p != s {
			t.Errorf("ParseStage(%q) = %v, %v", s, p, err)
		}
		if i > 0 && Stages()[i-1] >= s {
			t.Errorf("stages out of order at %s", s)
		}
		if s.HasSnapshot() != (s <= StageNormalized) {
			t.Errorf("%s HasSnapshot = %v", s, s.HasSnapshot())
		}
	}
	if !slices.Equal(got, goldenStages) {
		t.Errorf("stage names changed:\n got  %q\n want %q", got, goldenStages)
	}
	if StageNone.IsValid() || StageNone.String() != "none" || Stage(200).String() != "stage(200)" {
		t.Error("StageNone / unknown stage")
	}
	for _, bad := range []string{"none", "", "Loaded", "load"} {
		if _, err := ParseStage(bad); err == nil {
			t.Errorf("ParseStage(%q) succeeded", bad)
		}
	}
}

func TestOpNames(t *testing.T) {
	var got []string
	for _, o := range Ops() {
		got = append(got, o.String())
		if p, err := ParseOp(o.String()); err != nil || p != o {
			t.Errorf("ParseOp(%q) = %v, %v", o, p, err)
		}
		if !o.AllowedIn(o.Stage()) {
			t.Errorf("%s not allowed in its home stage %s", o, o.Stage())
		}
	}
	if !slices.Equal(got, goldenOps) {
		t.Errorf("op names changed:\n got  %q\n want %q", got, goldenOps)
	}
	// GitLab flattens per keyword when the entry builds its value, not while
	// resolving !reference.
	if !OpFlatten.AllowedIn(StageComposed) || OpFlatten.AllowedIn(StageReferenced) || OpFlatten.Stage() != StageComposed {
		t.Errorf("flatten is an entry-stage (composed) op, not a referenced one")
	}
	if OpNone.IsValid() || OpNone.Stage() != StageNone || OpNone.AllowedIn(StageLoaded) || Op(99).String() != "op(99)" {
		t.Error("OpNone / unknown op")
	}
	if _, err := ParseOp("none"); err == nil {
		t.Error(`ParseOp("none") succeeded`)
	}
}

func TestTextMarshalling(t *testing.T) {
	type rec struct {
		Op    Op
		Stage Stage
		Path  Path
	}
	in := rec{OpYAMLMerge, StageComposed, KeyPath("build").Key("rules").Index(0)}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"Op":"yaml-merge","Stage":"composed","Path":"build.rules[0]"}`; string(b) != want {
		t.Errorf("json = %s, want %s", b, want)
	}
	var out rec
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Op != in.Op || out.Stage != in.Stage || !out.Path.Equal(in.Path) {
		t.Errorf("round trip = %+v", out)
	}
	if _, err := json.Marshal(rec{}); err == nil {
		t.Error("marshalling OpNone must fail")
	}
}

func TestDetailOps(t *testing.T) {
	details := []Detail{
		ParseDetail{}, CoerceDetail{}, AliasDetail{}, YAMLMergeDetail{}, DuplicateKeyDetail{},
		InterpolateDetail{}, InputDefaultDetail{}, IncludeMergeDetail{}, OverrideDetail{},
		ExtendsDetail{}, ReferenceDetail{}, FlattenDetail{}, InjectDetail{}, DefaultDetail{},
		InheritVariablesDetail{}, NormalizeDetail{}, MatrixExpandDetail{}, PolicyInjectDetail{},
	}
	// One Detail type per op, in op order.
	if len(details) != len(Ops()) {
		t.Fatalf("%d detail types for %d ops", len(details), len(Ops()))
	}
	for i, d := range details {
		if d.Op() != Ops()[i] {
			t.Errorf("detail %T has op %s, want %s", d, d.Op(), Ops()[i])
		}
		_ = d.String()
	}
}

func TestDetailStrings(t *testing.T) {
	tests := []struct {
		d    Detail
		want string
	}{
		{ParseDetail{Lexeme: "on", Style: StylePlain, Tag: "!!bool"}, `lexeme "on" style plain tag !!bool`},
		{ExtendsDetail{Chain: []ExtendsLink{{Name: "build"}, {Name: ".base"}, {Name: ".common"}}}, "build → .base → .common"},
		{ReferenceDetail{Target: KeyPath(".setup", "script")}, "!reference [.setup, script]"},
		{InjectDetail{Reason: "edge stage .pre", Upstream: "lib/gitlab/ci/config/stages.rb:9"}, "edge stage .pre (lib/gitlab/ci/config/stages.rb:9)"},
		{MatrixExpandDetail{Instance: 2, Total: 5, Name: "build 2/5"}, `instance 2/5 "build 2/5"`},
	}
	for _, tt := range tests {
		if got := tt.d.String(); got != tt.want {
			t.Errorf("%T.String() = %q, want %q", tt.d, got, tt.want)
		}
	}
	e := ExtendsDetail{Chain: []ExtendsLink{{Name: "build"}, {Name: ".base"}}}
	if e.Job() != "build" || e.Base() != ".base" || (ExtendsDetail{}).Job() != "" || (ExtendsDetail{}).Base() != "" {
		t.Error("ExtendsDetail Job/Base")
	}
	if StyleDoubleQuoted.String() != "double-quoted" || !StyleSingleQuoted.IsQuoted() || StylePlain.IsQuoted() || Style(99).String() != "style(99)" {
		t.Error("Style")
	}
}
