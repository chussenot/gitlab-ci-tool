package diag

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

var update = flag.Bool("update", false, "append newly registered codes to testdata/codes.golden")

const goldenPath = "testdata/codes.golden"

// TestRegistryWellFormed checks every entry on its own.
func TestRegistryWellFormed(t *testing.T) {
	seen := map[Code]bool{}
	names := map[string]bool{}
	for _, info := range registry {
		c := info.Code
		if !c.WellFormed() {
			t.Errorf("%q: malformed code", c)
			continue
		}
		if seen[c] {
			t.Errorf("%s: registered twice", c)
		}
		seen[c] = true
		if info.Name == "" || names[info.Name] {
			t.Errorf("%s: empty or duplicate Name %q", c, info.Name)
		}
		names[info.Name] = true
		if !strings.HasPrefix(info.Name, c.Mnemonic()) {
			t.Errorf("%s: Name %q does not start with the mnemonic", c, info.Name)
		}
		m, ok := LookupMnemonic(c.Mnemonic())
		if !ok {
			t.Errorf("%s: unknown mnemonic", c)
			continue
		}
		if info.Stage != m.Stage {
			t.Errorf("%s: stage %v, family %s has %v", c, info.Stage, m.Name, m.Stage)
		}
		if !info.Severity.IsValid() {
			t.Errorf("%s: invalid severity", c)
		}
		if info.Title == "" {
			t.Errorf("%s: no title", c)
		}
		if strings.ContainsAny(info.Title+info.GitLab, "\n|") || strings.Contains(info.Description, "\n") {
			t.Errorf("%s: title, description and GitLab template must be one line, and the table cells (title, GitLab) without |", c)
		}
		if m.Name == "LINT" && info.GitLab != "" {
			t.Errorf("%s: a LINT code is by definition not reported by GitLab", c)
		}
	}
}

// TestCodeConstantsMatchNames checks that Info.Name names the constant that
// holds the code, by checking the constants this file can see.
func TestCodeConstantsMatchNames(t *testing.T) {
	consts := map[string]Code{
		"YAMLSyntax": YAMLSyntax, "EXTCircular": EXTCircular, "SRCNotFound": SRCNotFound,
		"TOOLUnsupported": TOOLUnsupported, "LINTDuplicateKey": LINTDuplicateKey, "REFNotFound": REFNotFound,
		"INCMaxIncludes": INCMaxIncludes,
	}
	for name, c := range consts {
		if got := c.Info().Name; got != name {
			t.Errorf("%s: Name %q, want %q", c, got, name)
		}
	}
}

// TestCodesStable compares the registry with testdata/codes.golden: a code
// once registered keeps its number and constant name forever. With -update,
// new codes are appended; a code missing from the registry or renamed is
// still an error.
func TestCodesStable(t *testing.T) {
	data, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	golden := map[Code]string{}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			lines = append(lines, line)
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 {
			t.Fatalf("%s: malformed line %q", goldenPath, line)
		}
		golden[Code(f[0])] = f[1]
		lines = append(lines, line)
	}
	for c, name := range golden {
		info, ok := Lookup(c)
		if !ok {
			t.Errorf("%s (%s) was registered and is gone: codes are never removed, retire it instead", c, name)
			continue
		}
		if info.Name != name {
			t.Errorf("%s was %s and is now %s: codes are never renamed", c, name, info.Name)
		}
	}
	var added []string
	for _, info := range Codes() {
		if _, ok := golden[info.Code]; !ok {
			added = append(added, fmt.Sprintf("%s %s", info.Code, info.Name))
		}
	}
	if len(added) == 0 {
		return
	}
	if !*update {
		t.Fatalf("codes not in %s (run go test ./internal/diag -run TestCodesStable -update):\n%s", goldenPath, strings.Join(added, "\n"))
	}
	if t.Failed() {
		return
	}
	out := strings.Join(append(lines, added...), "\n") + "\n"
	if err := os.WriteFile(goldenPath, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCodeParts(t *testing.T) {
	for _, tc := range []struct {
		c    Code
		m    string
		n    int
		well bool
	}{
		{"EXT004", "EXT", 4, true},
		{"LINT120", "LINT", 120, true},
		{"EXT000", "", -1, false},
		{"EX4", "", -1, false},
		{"ext004", "", -1, false},
		{"EXT04", "", -1, false},
		{"", "", -1, false},
		{"EXT0041", "", -1, false},
	} {
		if got := tc.c.Mnemonic(); got != tc.m {
			t.Errorf("%q.Mnemonic() = %q, want %q", tc.c, got, tc.m)
		}
		if got := tc.c.Number(); got != tc.n {
			t.Errorf("%q.Number() = %d, want %d", tc.c, got, tc.n)
		}
		if got := tc.c.WellFormed(); got != tc.well {
			t.Errorf("%q.WellFormed() = %v", tc.c, got)
		}
	}
}

func TestCodesSorted(t *testing.T) {
	infos := Codes()
	if len(infos) != len(registry) {
		t.Fatalf("Codes() has %d entries, registry %d", len(infos), len(registry))
	}
	if infos[0].Code != YAMLSyntax || infos[len(infos)-1].Code != TOOLInjections {
		t.Errorf("Codes() order: first %s, last %s", infos[0].Code, infos[len(infos)-1].Code)
	}
}

func TestSeverityText(t *testing.T) {
	for _, s := range []Severity{SeverityError, SeverityWarning, SeverityInfo} {
		b, err := s.MarshalText()
		if err != nil {
			t.Fatal(err)
		}
		var back Severity
		if err := back.UnmarshalText(b); err != nil || back != s {
			t.Errorf("%v: round trip gave %v, %v", s, back, err)
		}
	}
	if _, err := Severity(0).MarshalText(); err == nil {
		t.Error("zero severity marshalled")
	}
	if Severity(9).String() != "severity(9)" {
		t.Error(Severity(9).String())
	}
}

func TestUnregisteredCodePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("New with an unregistered code did not panic")
		}
	}()
	New("ZZZ999", prov.Path{}, nil)
}

func TestFeatureIDs(t *testing.T) {
	for id, want := range map[string]bool{
		"include.project": true, "yaml.limits.raw-size": true, "extends": true,
		"": false, "Include": false, ".x": false, "a..b": false, "a b": false,
	} {
		if got := featureIDOK(id); got != want {
			t.Errorf("featureIDOK(%q) = %v", id, got)
		}
	}
}

// YAML009 described a patch that GitLab 19.7.0 does not have: it is retired
// (still listed, never emitted), and EXT003 says what GitLab checks.
func TestRetiredAndWordedCodes(t *testing.T) {
	info, ok := Lookup(YAMLTagDirectives)
	if !ok || !info.Retired {
		t.Errorf("YAML009 must stay registered and retired: %+v", info)
	}
	if info.GitLab != "" {
		t.Errorf("a retired YAML009 still has a GitLab message %q", info.GitLab)
	}
	defer func() {
		if recover() == nil {
			t.Error("New(YAML009) did not panic: a retired code must not be emitted")
		}
	}()
	ext, _ := Lookup(EXTTooDeep)
	if ext.GitLab != "<key>: nesting too deep in `extends`" || !strings.Contains(ext.Description, "ancestors.count > 10") {
		t.Errorf("EXT003: %q / %q", ext.GitLab, ext.Description)
	}
	New(YAMLTagDirectives, prov.Path{}, nil)
}
