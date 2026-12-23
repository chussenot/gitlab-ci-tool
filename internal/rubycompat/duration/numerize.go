package duration

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// numerize is Numerizer.numerize of numerizer 0.2.0: number words to digits
// ("twenty one" to "21", "one and a half" to "1.5"). Ruby's lookahead
// (?=$|\W) is not available in Go, so a pattern here ends in an empty marker
// group followed by (?:\W|$) and gsubLA replaces up to the marker only.

type pair struct {
	word string
	val  string
}

type numPair struct {
	word string
	val  int
}

var (
	directNums = []pair{
		{"eleven", "11"}, {"twelve", "12"}, {"thirteen", "13"}, {"fourteen", "14"}, {"fifteen", "15"},
		{"sixteen", "16"}, {"seventeen", "17"}, {"eighteen", "18"}, {"nineteen", "19"}, {"ninteen", "19"},
		{"zero", "0"}, {"ten", "10"},
		// Ruby's [\b^$] is a class of backspace, ^ and $: a lone "a" never becomes 1.
		{`a[\x08^$]`, "1"},
	}
	singleNums = []numPair{{"one", 1}, {"two", 2}, {"three", 3}, {"four", 4}, {"five", 5}, {"six", 6}, {"seven", 7}, {"eight", 8}, {"nine", 9}}
	tenPrefix  = []numPair{{"twenty", 20}, {"thirty", 30}, {"forty", 40}, {"fourty", 40}, //nolint:misspell // numerizer's own spelling
		{"fifty", 50}, {"sixty", 60}, {"seventy", 70}, {"eighty", 80}, {"ninety", 90}}
	bigPrefix = []struct {
		word string
		val  *big.Int
	}{
		{"hundred", big.NewInt(100)}, {"thousand", big.NewInt(1000)}, {"million", big.NewInt(1_000_000)},
		{"billion", big.NewInt(1_000_000_000)}, {"trillion", big.NewInt(1_000_000_000_000)},
	}
	fractions = []numPair{
		{"half", 2}, {"third(s)?", 3}, {"fourth(s)?", 4}, {"quarter(s)?", 4}, {"fifth(s)?", 5},
		{"sixth(s)?", 6}, {"seventh(s)?", 7}, {"eighth(s)?", 8}, {"nineth(s)?", 9}, //nolint:misspell // numerizer's own spelling
	}
	singleOrdinals = []numPair{{"first", 1}, {"third", 3}, {"fourth", 4}, {"fifth", 5}, {"sixth", 6}, {"seventh", 7}, {"eighth", 8}, {"ninth", 9}}
	directOrdinals = []pair{
		{"tenth", "10"}, {"eleventh", "11"}, {"twelfth", "12"}, {"thirteenth", "13"}, {"fourteenth", "14"},
		{"fifteenth", "15"}, {"sixteenth", "16"}, {"seventeenth", "17"}, {"eighteenth", "18"}, {"nineteenth", "19"},
		{"twentieth", "20"}, {"thirtieth", "30"}, {"fourtieth", "40"}, {"fiftieth", "50"}, {"sixtieth", "60"},
		{"seventieth", "70"}, {"eightieth", "80"}, {"ninetieth", "90"},
	}

	hyphen       = regexp.MustCompile(` +|([^\d])-([^\d])`)
	fractionEval = regexp.MustCompile(`(?i)(\d+)(?: | and |-)+(?:<num>|[ \t\n\v\f\r])*(\d+)[ \t\n\v\f\r]*/[ \t\n\v\f\r]*(\d+)`)
	andPattern   = regexp.MustCompile(`(?i)<num>(\d+)( | and )<num>(\d+)()(?:[^\w]|$)`)
	numTag       = regexp.MustCompile(`<num>`)
)

const (
	ws = `[ \t\n\v\f\r]`
	// la stands for the lookahead (?=$|\W): the marker group, then the char.
	la = `()(?:\W|$)`
)

func lastTwo(w string) string { return w[len(w)-2:] }

// patterns holds the compiled patterns of numerize: a fixed set, built from the
// word tables, that costs most of a Parse to compile.
var patterns sync.Map

func compiled(pattern string) *regexp.Regexp {
	if re, ok := patterns.Load(pattern); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(pattern)
	patterns.Store(pattern, re)
	return re
}

func numerize(s string) string {
	s = hyphen.ReplaceAllString(s, "${1} ${2}")

	for _, dn := range directNums {
		s = gsubLA(s, compiled(`(?im)(^|\W)`+dn.word+la), func(m []string) string { return m[1] + "<num>" + dn.val })
	}
	for _, dn := range singleNums {
		s = gsubLA(s, compiled(`(?im)(^|\W)`+dn.word+la), func(m []string) string { return m[1] + "<num>" + strconv.Itoa(dn.val) })
	}

	for _, tp := range tenPrefix {
		for _, dn := range singleNums {
			s = gsubLA(s, compiled(`(?im)(^|\W)`+tp.word+dn.word+la), func(m []string) string {
				return m[1] + "<num>" + strconv.Itoa(tp.val+dn.val)
			})
		}
		for _, dn := range singleOrdinals {
			s = gsubLA(s, compiled(`(?im)(^|\W)`+tp.word+`(`+ws+`)?`+dn.word+la), func(m []string) string {
				return m[1] + "<num>" + strconv.Itoa(tp.val+dn.val) + lastTwo(dn.word)
			})
		}
		s = gsubLA(s, compiled(`(?im)(^|\W)`+tp.word+la), func(m []string) string { return m[1] + "<num>" + strconv.Itoa(tp.val) })
	}

	for _, tp := range fractions {
		d := strconv.Itoa(tp.val)
		s = gsubLA(s, compiled(`(?im)a `+tp.word+la), func([]string) string { return "<num>1/" + d })
		s = gsubLA(s, compiled(`(?im)`+ws+tp.word+la), func([]string) string { return "/" + d })
	}

	for _, on := range directOrdinals {
		s = gsubLA(s, compiled(`(?im)(^|\W)`+on.word+la), func(m []string) string { return m[1] + "<num>" + on.val + lastTwo(on.word) })
	}
	for _, on := range singleOrdinals {
		s = gsubLA(s, compiled(`(?im)(^|\W)`+on.word+la), func(m []string) string { return m[1] + "<num>" + strconv.Itoa(on.val) + lastTwo(on.word) })
	}

	// Fractions preceded by another number: "1 and 1/2" is 1.5.
	s = replaceFunc(fractionEval, s, func(m []string) string {
		return rstr.Float(toF(m[1]) + toF(m[2])/toF(m[3]))
	})

	for _, bp := range bigPrefix {
		re := compiled(`(?i)(?:<num>)?(\d*) *` + bp.word)
		s = replaceFunc(re, s, func(m []string) string {
			if m[1] == "" {
				return bp.val.String()
			}
			n, _ := new(big.Int).SetString(m[1], 10)
			return "<num>" + n.Mul(n, bp.val).String()
		})
		s = andition(s)
	}
	s = andition(s)

	return numTag.ReplaceAllString(s, "")
}

func toF(digits string) float64 {
	f, _ := strconv.ParseFloat(digits, 64)
	return f
}

// andition is Numerizer.andition: "<num>20 <num>1" and "<num>100 and <num>5"
// are added when the first has more digits than the second, or "and" joins them.
func andition(s string) string {
	pos := 0
	for {
		loc := andPattern.FindStringSubmatchIndex(s[pos:])
		if loc == nil {
			return s
		}
		m := make([]string, len(loc)/2)
		for i := range m {
			if loc[2*i] >= 0 {
				m[i] = s[pos+loc[2*i] : pos+loc[2*i+1]]
			}
		}
		start, end := pos+loc[0], pos+loc[8] // the marker group ends the match proper
		if strings.Contains(m[2], "and") || len(m[1]) > len(m[3]) {
			a, _ := new(big.Int).SetString(m[1], 10)
			b, _ := new(big.Int).SetString(m[3], 10)
			s = s[:start] + "<num>" + a.Add(a, b).String() + s[end:]
			pos = 0
			continue
		}
		pos = end
	}
}

// replaceFunc is gsub with a block: fn gets the whole match and its groups.
func replaceFunc(re *regexp.Regexp, s string, fn func(m []string) string) string {
	var b strings.Builder
	last := 0
	for _, loc := range re.FindAllStringSubmatchIndex(s, -1) {
		m := make([]string, len(loc)/2)
		for i := range m {
			if loc[2*i] >= 0 {
				m[i] = s[loc[2*i]:loc[2*i+1]]
			}
		}
		b.WriteString(s[last:loc[0]])
		b.WriteString(fn(m))
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// gsubLA is gsub for a pattern ending in la: the replacement covers the match
// up to the marker group, so the char after it stays. A replacement holds no
// letter any numerizer pattern matches, so one match at a time from the start
// is the same as Ruby's single pass.
func gsubLA(s string, re *regexp.Regexp, fn func(m []string) string) string {
	for {
		loc := re.FindStringSubmatchIndex(s)
		if loc == nil {
			return s
		}
		m := make([]string, len(loc)/2)
		for i := range m {
			if loc[2*i] >= 0 {
				m[i] = s[loc[2*i]:loc[2*i+1]]
			}
		}
		marker := loc[len(loc)-2]
		s = s[:loc[0]] + fn(m) + s[marker:]
	}
}
