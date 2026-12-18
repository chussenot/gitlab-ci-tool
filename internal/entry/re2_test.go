package entry

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"regexp/syntax"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// The verdicts below were recorded from the re2 gem GitLab 19.7 bundles.
func TestRE2Verdict(t *testing.T) {
	for _, tc := range []struct {
		pattern        string
		valid, certain bool
	}{
		{`\d+%`, true, true},
		{`(`, false, true},
		{`\Ca`, true, true}, // Go refuses \C
		{`a\C`, true, true},
		{`\C+`, true, true},
		{`\C*x`, true, true},
		{`\C{2}`, true, true},
		{`\Q\C`, true, true},
		{`[\C]`, false, true},
		{`[[:alpha:]\C]`, false, true},
		{`[]\C]`, false, true},
		{`\p{Greek}`, true, true},
		{`[^\p{^Lu}\PN]`, true, true},
		{`\pL`, true, true},
		{`\p{Any}`, true, true},
		{`\p{Garay}`, false, true}, // Unicode 16: Go knows it
		{`\p{greek}`, false, true}, // Go folds the case of a name
		{`\p{Letter}`, false, true},
		{`\pl`, false, true},
		{`[a\p{Cn}]`, false, true},
		{`\Q\p{Garay}\E`, true, true},
		{`\\p{Garay}`, true, true},
		{`[\\\p{Garay}]`, false, true},
		{`\p{`, false, true},
		{`(?P<n>a)`, true, true},
		{`(?P<a b>a)`, false, true},
		{`(?P<é>a)`, false, false}, // RE2 takes it; Go does not
		{`(?P<·>a)`, false, false}, // RE2 refuses it: U+00B7 is not a word character
		{strings.Repeat("(", 1001) + strings.Repeat(")", 1001), false, false}, // RE2 takes it
		{`\pL{50}`, true, true},
		{`\pL{200}`, true, false}, // RE2 takes it: the bound is not tight
		{`(?:a{0,500}){0}`, true, true},
		{`(?:(?:a{0,500}){0}){31}`, false, true}, // Go takes it: it does not look under {0}
		{`(?:(?:a{500}){0}b{2}){2}`, true, true},
		{`\P{^L}{1000}`, true, false},                // RE2: pattern too large
		{strings.Repeat(`a{1000}`, 340), true, true}, // RE2 takes it
		{strings.Repeat(`a{1000}`, 700), true, false},
		{"\xff", false, false},
	} {
		valid, certain := re2Verdict(tc.pattern)
		if valid != tc.valid || certain != tc.certain {
			t.Errorf("re2Verdict(%.40q) = %v, %v; want %v, %v", tc.pattern, valid, certain, tc.valid, tc.certain)
		}
	}
}

// TestRE2Differential compares re2Verdict with the re2 gem on generated
// patterns: every certain verdict must be RE2's. It needs the oracle's Ruby,
// so it runs only when GCT_RE2_PROBE holds the command of
// testdata/re2_probe.rb. GCT_RE2_SEED changes the random patterns.
func TestRE2Differential(t *testing.T) {
	probe := os.Getenv("GCT_RE2_PROBE")
	if probe == "" {
		t.Skip("GCT_RE2_PROBE is not set: see testdata/re2_probe.rb")
	}
	patterns, bound := re2Corpus()
	in, _ := json.Marshal(patterns)
	args := strings.Fields(probe)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = bytes.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var ok []bool
	if err := json.Unmarshal(out, &ok); err != nil || len(ok) != len(patterns) {
		t.Fatalf("probe output: %v (%d answers for %d patterns)", err, len(ok), len(patterns))
	}
	undecided, wrong := 0, 0
	for i, p := range patterns {
		valid, certain := re2Verdict(p)
		switch {
		case i >= bound && !ok[i]:
			t.Errorf("RE2 refuses %.40q (%d bytes), under the bound of re2Cost", p, len(p))
		case !certain:
			undecided++
		case valid != ok[i]:
			if wrong++; wrong <= 50 {
				t.Errorf("re2Verdict(%.80q) = %v, RE2 says %v", p, valid, ok[i])
			}
		}
	}
	for name := range re2Groups {
		if valid, certain := re2Verdict(`\p{` + name + `}`); !valid || !certain {
			t.Errorf("re2Groups has %q, which Go refuses", name)
		}
	}
	t.Logf("%d patterns, %d not decided, %d wrong", len(patterns), undecided, wrong)
}

func re2Corpus() (out []string, bound int) {
	// Unicode group names: Go's tables, and spellings Go normalises.
	names := map[string]bool{"Any": true, "ASCII": true, "Assigned": true, "Cn": true, "LC": true, "L&": true, "any": true, "greek": true, "Gre_ek": true, "lu": true, "IsGreek": true, "sc=Greek": true, "": true, "^": true, "^^L": true}
	for _, table := range []map[string]*unicode.RangeTable{unicode.Categories, unicode.Scripts, unicode.Properties, unicode.FoldCategory, unicode.FoldScript} {
		for name := range table {
			names[name] = true
		}
	}
	for name := range unicode.CategoryAliases {
		names[name] = true
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		out = append(out, `\p{`+n+`}`, `\P{`+n+`}`, `\p{^`+n+`}`, `[\p{`+n+`}]`, `\p`+n, `(?i)\p{`+n+`}`, `\Q\p{`+n+`}`, `\\p{`+n+`}`)
	}
	// Every ASCII character after a backslash and in the other places where
	// a character changes the parse.
	for c := 0; c < 128; c++ {
		s := string(rune(c))
		out = append(out, `\`+s, `[\`+s+`]`, `\`+s+`a`, `a\`+s, `\`+s+`+`, `\`+s+`{2}`, `[a\`+s+`]`, `[\`+s+`-z]`, `[!-\`+s+`]`, `\`+s+`1`, s, s+s, `a`+s, s+`a`, `[`+s+`]`, `(?`+s+`)`, `(?`+s+`:a)`, `a{`+s+`}`, `(`+s+`)`, `(?i`+s+`)a`, `(?-`+s+`)a`, `\Q`+s+`\E`, `\Q`+s, `[[:`+s+`:]]`, `\p`+s, `\P`+s, `\x`+s, `\x{`+s+`}`, `\0`+s, `\c`+s, `(?P<`+s+`>a)`, `(?<a`+s+`>a)`)
	}
	// Random concatenations of tokens, valid or not on their own.
	tokens := []string{"a", "b", ".", "^", "$", "*", "+", "?", "*?", "+?", "??", "{2}", "{2,}", "{2,3}", "{,3}", "{3,2}", "{1000}", "{1001}", "{0}", "{0,0}", "{0,1000}", "{30}", "{", "}", "(", ")", "(?:", "(?i)", "(?i:", "(?P<n>", "(?<n>", "(?P=n)", "(?'n'", "(?=", "(?!", "(?<=", "(?<!", "(?#c)", "(?m)", "(?s)", "(?U)", "(?-i)", "(?i-s)", "(?ims-U:", "(?)", "(?-)", "(?i-)", "(?^)", "(?x)", "|", "[", "]", "[^", "^]", "[a-z]", "[z-a]", "[]a]", "[^]a]", "[a-]", "[-a]", "[a-\\d]", "[\\d-z]", "[[:alpha:]]", "[[:^alpha:]]", "[[:word:]]", "[[:foo:]]", "[:alpha:]", "[:", ":]", "[[=a=]]", "[[.a.]]", "[a&&b]", "[[a]]", "\\d", "\\D", "\\w", "\\W", "\\s", "\\S", "\\b", "\\B", "\\A", "\\z", "\\Z", "\\G", "\\C", "\\X", "\\R", "\\h", "\\H", "\\v", "\\V", "\\K", "\\N", "\\e", "\\a", "\\f", "\\t", "\\n", "\\r", "\\1", "\\0", "\\07", "\\08", "\\012", "\\377", "\\400", "\\8", "\\x41", "\\x4", "\\xg", "\\x{41}", "\\x{110000}", "\\x{10FFFF}", "\\x{}", "\\x{d800}", "\\u0041", "\\cA", "\\Q", "\\E", "\\pL", "\\PL", "\\p{L}", "\\p{^L}", "\\P{^L}", "\\p{Greek}", "\\p{greek}", "\\p{Garay}", "\\pZ", "\\pz", "\\p{", "\\p", "\\P", "\\", "\\\\", "\\_", "\\-", "\\ ", "\\#", "\\/", "\\<", "\\>", "é", "\\é", "[é-ü]", "ǅ", "K", " ", "#", "-", "\n", "\\\n", "(?i)é", "(?i)k", "(?i)[k-s]", "\x00", "/", "[\\C]", "[\\b]", "[\\pL]", "[^\\pL]", "[\\n]", "[\\1]", "[a-a]", "[--a]", "[a--]", "[[]", "[]]", "[\\]]", "[^\\x00-\\x{10FFFF}]", "[^\\n]", "\\pN", "\\pNd", "(?P<>a)", "(?P<1>a)", "(?P<n-1>a)", "(?P<é>a)", "(?<é>a)", "(?P<n>a)(?P<n>b)", "(?P", "(?<", "(?i", "x**", "x+*", "x?+", "x{2}*", "x*{2}", "^*", "$+", "\\b+", "(?:)*", "()", "(|a)", "a||b", "(*)", "a{1", "a{1,", "a{-1}", "a{ 1}", "a{01}", "a{99999}", "a{1000,}", "a{1001,}", "a{0,1001}"}
	seed, _ := strconv.ParseInt(os.Getenv("GCT_RE2_SEED"), 10, 64)
	r := rand.New(rand.NewSource(seed))
	out = append(out, tokens...)
	for i := 0; i < 150000; i++ {
		var b strings.Builder
		for j := 1 + r.Intn(5); j > 0; j-- {
			b.WriteString(tokens[r.Intn(len(tokens))])
		}
		out = append(out, b.String())
	}
	// Nested and sibling repetitions around the 1000 limit.
	counts := []string{"{0}", "{0}", "{0,0}", "{0,1}", "{1}", "{1,}", "{0,}", "{3}", "{1000}", "{999}", "{334}", "{333}", "{2,333}", "{0,1000}", "{1000,}", "{2}", "{10}", "{31}", "{32}", "{100}", "{500}", "{0,2}", "{2,}", "{10,}", "{0,500}", "*", "+", "?"}
	for i := 0; i < 40000; i++ {
		p := "a"
		for j := 1 + r.Intn(5); j > 0; j-- {
			p = "(?:" + p + ")" + counts[r.Intn(len(counts))]
			if r.Intn(3) == 0 {
				p += "b" + counts[r.Intn(len(counts))]
			}
		}
		out = append(out, p)
	}
	// Each atom repeated until re2Cost reaches RE2's limit, twice what
	// re2Verdict calls certain: RE2 must still compile it, or re2Cost is not
	// an upper bound.
	bound = len(out)
	atoms := []string{"a", "é", "€", "😀", "(?:)", "(a)", "a?", "a*", "^", `\b`, ".", "(?s:.)", `\C`, "[a-c]", "[^a]", `\d`, `\w`, `\W`, "(?i:a)", "(?i:k)", "(?i:é)", "(?i:ǅ)", "(?i:ß)", "(?i:σ)", "(?i:[k-s])", "(?i:[^k])", "(?:a|bc)", "(?:ax|by|cz)*", "(?:a|b|[c-e]|é)+?", "[é-ü]", `[\x{80}-\x{10FFFF}]`, `[\x{801}-\x{FFFE}]`, `[\x{10001}-\x{10FFFE}]`, `[\x{81}-\x{10FFFE}]`, `[^\x{100}\x{1000}\x{10000}]`, "a{2,5}", "a{0,3}", "a{3,}", "(?:a?b){3}", "(?:a+){3,}", "(?:a*)*", `[\pL\pN]`, `[^\pL\pN_]`, `(?i)\p{Lu}`, `(?i)\pL`, `(?i)\p{Greek}`, `[\p{Greek}\p{Han}]`, `[\x{100}\x{102}\x{104}\x{106}\x{1000}\x{1002}\x{10000}\x{10002}]`, `(?i:[\x{100}-\x{17f}])`, "(?P<n>a|b)", "x*y", "a|b", "^a$", `\Aa\z`, `(?m)^a$`}
	for name := range re2Groups {
		atoms = append(atoms, `\p{`+name+`}`, `\P{`+name+`}`)
	}
	sort.Strings(atoms)
	for _, atom := range atoms {
		re, err := syntax.Parse(strings.ReplaceAll(atom, `\C`, `(?s:.)`), syntax.Perl)
		if err != nil {
			panic(err)
		}
		const limit = 2*re2MaxCertainCost - 100
		if re2NodeCost(re) <= 0 {
			panic(atom)
		}
		if n := limit / (1000*re2NodeCost(re) + 2); n > 0 {
			if valid, _ := re2Verdict("(?:" + atom + "){1000}"); valid { // not an atom with a repetition
				out = append(out, strings.Repeat("(?:"+atom+"){1000}", n))
			}
		}
		out = append(out, strings.Repeat("(?:"+atom+")", limit/re2NodeCost(re)))
	}
	return out, bound
}
