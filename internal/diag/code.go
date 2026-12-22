package diag

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// Code identifies a kind of diagnostic: a mnemonic of upper-case letters
// naming the stage family, then exactly three digits ("YAML001", "EXT004").
// Codes are registered once in this package's registry (see Lookup) and are
// never reused or renumbered; a retired code stays reserved.
//
// The zero Code is not a code.
type Code string

// Mnemonic returns the letter prefix of c ("EXT" for "EXT004"), or "" when c
// is not well formed.
func (c Code) Mnemonic() string {
	m, _, ok := c.split()
	if !ok {
		return ""
	}
	return m
}

// Number returns the three-digit number of c (4 for "EXT004"), or -1 when c is
// not well formed.
func (c Code) Number() int {
	_, n, ok := c.split()
	if !ok {
		return -1
	}
	return n
}

// WellFormed reports whether c is a mnemonic of upper-case ASCII letters
// followed by exactly three digits, the number not being 000. It does not
// check that c is registered: use Lookup for that.
func (c Code) WellFormed() bool {
	_, _, ok := c.split()
	return ok
}

// Info returns the registry entry of c. It panics when c is not registered:
// an unregistered code is a programming error that the registry tests catch.
func (c Code) Info() Info {
	info, ok := Lookup(c)
	if !ok {
		panic(fmt.Sprintf("diag: unregistered code %q", string(c)))
	}
	return info
}

// String returns the code as written ("EXT004").
func (c Code) String() string { return string(c) }

func (c Code) split() (mnemonic string, number int, ok bool) {
	s := string(c)
	if len(s) < 4 {
		return "", 0, false
	}
	m, digits := s[:len(s)-3], s[len(s)-3:]
	for _, r := range m {
		if r < 'A' || r > 'Z' {
			return "", 0, false
		}
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return "", 0, false
		}
	}
	n, _ := strconv.Atoi(digits)
	if n == 0 {
		return "", 0, false
	}
	return m, n, true
}

// Severity is how serious a diagnostic is. The zero value is not a severity.
type Severity uint8

// The severities, from the most to the least serious.
const (
	// SeverityError makes the configuration invalid (in the GitLab view when
	// the diagnostic is Reported).
	SeverityError Severity = iota + 1
	// SeverityWarning is a problem that does not make the configuration
	// invalid (GitLab's own warnings, and most extended-view findings).
	SeverityWarning
	// SeverityInfo is a remark: something the user may want to know.
	SeverityInfo
)

var severityNames = [...]string{"", "error", "warning", "info"}

// String returns "error", "warning" or "info", or "severity(N)" for an
// invalid value. The names are part of the output contract.
func (s Severity) String() string {
	if s.IsValid() {
		return severityNames[s]
	}
	return fmt.Sprintf("severity(%d)", uint8(s))
}

// IsValid reports whether s is SeverityError, SeverityWarning or SeverityInfo.
func (s Severity) IsValid() bool { return s >= SeverityError && s <= SeverityInfo }

// ParseSeverity returns the severity named name, as String spells it.
func ParseSeverity(name string) (Severity, error) {
	for s := SeverityError; s <= SeverityInfo; s++ {
		if severityNames[s] == name {
			return s, nil
		}
	}
	return 0, fmt.Errorf("diag: unknown severity %q", name)
}

// MarshalText implements encoding.TextMarshaler with the severity name.
func (s Severity) MarshalText() ([]byte, error) {
	if !s.IsValid() {
		return nil, fmt.Errorf("diag: cannot marshal invalid severity %d", uint8(s))
	}
	return []byte(s.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler with ParseSeverity.
func (s *Severity) UnmarshalText(b []byte) error {
	v, err := ParseSeverity(string(b))
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// Mnemonic describes one family of codes (architecture.md §6.2).
type Mnemonic struct {
	// Name is the letter prefix ("YAML").
	Name string
	// Stage is the stage every code of the family belongs to, or
	// prov.StageNone for families that any stage may emit (LINT, TOOL). SRC
	// codes belong to the include stage, which is where sources are fetched.
	Stage prov.Stage
	// Title is a short description of the family, for the reference page.
	Title string
}

// mnemonics lists every family, in the order of architecture.md §6.2. A
// family may have no code yet: it is reserved for the slice that implements
// its stage.
var mnemonics = []Mnemonic{
	{"YAML", prov.StageLoaded, "Loading: YAML syntax, document structure, size and depth limits, tags."},
	{"INP", prov.StageLoaded, "Interpolation: `spec:` headers, inputs and `$[[ ]]` blocks."},
	{"SRC", prov.StageIncluded, "Sources: fetching the content of a document."},
	{"INC", prov.StageIncluded, "Includes: include entries, limits and merging."},
	{"EXT", prov.StageExtended, "`extends:` resolution."},
	{"REF", prov.StageReferenced, "`!reference` resolution."},
	{"KEY", prov.StageComposed, "Entries: keys, types and values of the composed configuration."},
	{"NRM", prov.StageNormalized, "Normalisation: `parallel` and `parallel:matrix`, `needs` and `dependencies` rewriting."},
	{"LOG", prov.StageLogic, "Logical validations: stages, `needs`, `dependencies`, cycles."},
	{"RUL", prov.StageSimulate, "Rule evaluation and expressions."},
	{"LINT", prov.StageNone, "Extended-view findings GitLab does not report."},
	{"TOOL", prov.StageNone, "The tool itself: unsupported features and internal errors."},
}

// Mnemonics returns every code family, in reference order. The slice is newly
// allocated.
func Mnemonics() []Mnemonic {
	return append([]Mnemonic(nil), mnemonics...)
}

// LookupMnemonic returns the family named name.
func LookupMnemonic(name string) (Mnemonic, bool) {
	for _, m := range mnemonics {
		if m.Name == name {
			return m, true
		}
	}
	return Mnemonic{}, false
}

// Info is the registry entry of a code: its fixed meaning.
type Info struct {
	// Code is the code.
	Code Code
	// Name is the name of the Go constant that holds the code ("EXTCircular"),
	// so the reference page can point from a code to its constant.
	Name string
	// Severity is the default severity of a diagnostic with this code.
	Severity Severity
	// Stage is the stage that emits the code; prov.StageNone for codes that
	// any stage may emit (LINT, TOOL), whose diagnostics carry the emitting
	// stage instead.
	Stage prov.Stage
	// Title is a one-line summary, also the default Message of a diagnostic.
	Title string
	// Description explains the condition, what GitLab does about it and what
	// the tool does, in a few sentences.
	Description string
	// GitLab is GitLab's message template, verbatim, with placeholders in
	// angle brackets ("<key>: circular dependency detected in `extends`"),
	// or "" when GitLab does not report the condition.
	GitLab string
	// Upstream locates the GitLab source that raises the message, as
	// "path/to/file.rb:line" at the version the research read; may be empty.
	Upstream string
	// Incomplete marks codes that stand for a point the tool could not
	// analyse (an unsupported feature, an unreadable source). Recording one
	// makes every later diagnostic uncertain (Diagnostic.Certain) and the
	// analysis incomplete (List.ExitCode).
	Incomplete bool
	// Crash marks a condition on which GitLab itself crashes: a Ruby error
	// that nothing rescues. Pipeline creation then has its catch-all error
	// alone, and the CI Lint no result: in lint mode List.Add records the
	// feature id Crash holds as TOOLUnsupported instead.
	Crash string
	// Retired marks a code that is no longer emitted. It stays registered so
	// the number is never reused.
	Retired bool
}

// Reported reports whether GitLab reports the condition (GitLab != "").
func (i Info) Reported() bool { return i.GitLab != "" }

// byCode indexes the registry; built once from registry.
var byCode = func() map[Code]int {
	m := make(map[Code]int, len(registry))
	for i, info := range registry {
		m[info.Code] = i
	}
	return m
}()

// Lookup returns the registry entry of c.
func Lookup(c Code) (Info, bool) {
	i, ok := byCode[c]
	if !ok {
		return Info{}, false
	}
	return registry[i], true
}

// Codes returns every registered code's entry, retired ones included, sorted
// by mnemonic (in Mnemonics order) then number. The slice is newly allocated.
func Codes() []Info {
	order := make(map[string]int, len(mnemonics))
	for i, m := range mnemonics {
		order[m.Name] = i
	}
	out := append([]Info(nil), registry...)
	sortInfos(out, order)
	return out
}

func sortInfos(infos []Info, order map[string]int) {
	less := func(a, b Info) bool {
		ma, mb := order[a.Code.Mnemonic()], order[b.Code.Mnemonic()]
		if ma != mb {
			return ma < mb
		}
		return a.Code.Number() < b.Code.Number()
	}
	// Insertion sort: the registry is small and mostly sorted already.
	for i := 1; i < len(infos); i++ {
		for j := i; j > 0 && less(infos[j], infos[j-1]); j-- {
			infos[j], infos[j-1] = infos[j-1], infos[j]
		}
	}
}

// featureIDOK reports whether id looks like a compatibility feature id of
// docs/reference/gitlab-compatibility.md: lower-case dotted words such as
// "yaml.limits.raw-size" or "include.project".
func featureIDOK(id string) bool {
	if id == "" || strings.HasPrefix(id, ".") || strings.HasSuffix(id, ".") || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		lower, digit := r >= 'a' && r <= 'z', r >= '0' && r <= '9'
		if !lower && !digit && !strings.ContainsRune(".-:_", r) {
			return false
		}
	}
	return true
}
