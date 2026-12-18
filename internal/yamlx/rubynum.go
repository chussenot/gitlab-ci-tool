package yamlx

// Ruby 3.4.13's string-to-number conversions and base64 decoding, as Psych
// calls them: Float() (object.c rb_cstr_to_dbl_raise over missing/dtoa.c
// strtod), String#to_f (the same, without the bad-input check), String#to_i
// (bignum.c rb_int_parse_cstr, base 10) and String#unpack('m') (pack.c).
// testdata/golden/rubynum.jsonl records Ruby's answers for these functions;
// rubynum-ruby-3.3.14.jsonl records Ruby 3.3.14's, whose Float() is stricter
// (float33). Its String#to_f differs too ("1.e5".to_f is 1.0), but Psych calls
// to_f only on sexagesimal parts, digits and underscores, where both agree.

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// isRubySpace is Ruby's ISSPACE: " \t\n\v\f\r".
func isRubySpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

func isDecDigit(c byte) bool { return '0' <= c && c <= '9' }

// digitValue is ruby_digit36_to_number_table: the value of c as a digit, or
// -1.
func digitValue(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0')
	case 'a' <= c && c <= 'z':
		return int(c-'a') + 10
	case 'A' <= c && c <= 'Z':
		return int(c-'A') + 10
	}
	return -1
}

func isDigitOf(c byte, base int) bool {
	d := digitValue(c)
	return d >= 0 && d < base
}

// rubyFloat is Kernel#Float on a String: the value, and false where Ruby
// raises ArgumentError. ruby34 picks Ruby 3.4.13's parser; otherwise Ruby
// 3.3.14's stricter one is applied first (float33).
func rubyFloat(s string, ruby34 bool) (float64, bool) {
	if !ruby34 {
		var ok bool
		if s, ok = float33(s); !ok {
			return 0, false
		}
	}
	return rubyStrToDbl(s, true)
}

// reHexFraction33 is the only hexadecimal fraction Ruby 3.3.14's Float()
// accepts: digits on both sides of the point and a binary exponent.
var reHexFraction33 = regexp.MustCompile(`^[0-9a-fA-F]+\.[0-9a-fA-F]+[pP]`)

// float33 rejects what Ruby 3.3.14's Float() rejects and Ruby 3.4.13's
// accepts, and rewrites what 3.3.14 alone accepts into the form 3.4.13 reads
// the same way (util.c ruby_strtod and object.c rb_cstr_to_dbl of each).
// In decimal, every '.' needs a digit after it ("1." and "1.e5" raise). In
// hexadecimal, '_' is allowed only between two decimal digits and is then
// dropped ("0x0_1" is 1.0, "0x1_F" raises), and a fraction needs digits on
// both sides and an exponent ("0x1.8" raises, "0x1.8p1" is 3.0).
func float33(s string) (string, bool) {
	i := 0
	for i < len(s) && isRubySpace(s[i]) {
		i++
	}
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		body := s[i+2:]
		for j := 0; j < len(body); j++ {
			if body[j] == '_' && (j == 0 || j+1 == len(body) || !isDecDigit(body[j-1]) || !isDecDigit(body[j+1])) {
				return s, false
			}
		}
		body = strings.ReplaceAll(body, "_", "")
		if strings.Contains(body, ".") && !reHexFraction33.MatchString(body) {
			return s, false
		}
		return s[:i+2] + body, true
	}
	for j := 0; j < len(s); j++ {
		if s[j] == '.' && (j+1 == len(s) || !isDecDigit(s[j+1])) {
			return s, false
		}
	}
	return s, true
}

// rubyStrToF is String#to_f: lenient, 0.0 when nothing parses.
func rubyStrToF(s string) float64 {
	f, _ := rubyStrToDbl(s, false)
	return f
}

// rubyStrToDbl ports rb_str_to_dbl_raise and rb_cstr_to_dbl_raise. With
// badcheck (Float()) it reports false for input Ruby rejects; without it
// (to_f) it returns what parses of the prefix.
func rubyStrToDbl(s string, badcheck bool) (float64, bool) {
	if i := strings.IndexByte(s, 0); i >= 0 {
		if badcheck {
			return 0, false // "string for Float contains null byte"
		}
		s = s[:i] // a C string ends at NUL
	}
	p := 0
	for p < len(s) && isRubySpace(s[p]) {
		p++
	}
	if !badcheck && strings.HasPrefix(s[p:], "0x") || !badcheck && strings.HasPrefix(s[p:], "0X") {
		return 0, true
	}
	d, end := dtoaStrtod(s, p)
	if end == p {
		return d, !badcheck
	}
	if end == len(s) {
		return d, true
	}
	// Rebuild the number without underscores between digits, then parse
	// again (object.c: the `if (*end)` block).
	const dblDig = 15
	const bufSize = dblDig*4 + 10
	buf := make([]byte, 0, bufSize)
	initE := dblDig * 4
	e := initE
	var prev byte
	dotSeen := 0
	base := 10
	expLetter := byte('e')
	q := p
	if q < len(s) && (s[q] == '+' || s[q] == '-') {
		prev = s[q]
		buf = append(buf, prev)
		q++
	}
	if q < len(s) && s[q] == '0' {
		prev = '0'
		buf = append(buf, '0')
		q++
		next := byte(0)
		if q < len(s) {
			next = s[q]
		}
		switch next {
		case 'x', 'X':
			prev = 'x'
			buf = append(buf, 'x')
			base = 16
			expLetter = 'p'
			q++
			if q < len(s) && s[q] == '0' {
				for q < len(s) && s[q] == '0' {
					q++
				}
			}
		case '0':
			for q < len(s) && s[q] == '0' {
				q++
			}
		}
	}
	for q < end && len(buf) < e {
		prev = s[q]
		buf = append(buf, prev)
		q++
	}
	at := func(i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
scan:
	for q < len(s) {
		if s[q] == '_' {
			// Remove an underscore between digits.
			q++
			if len(buf) == 0 || !isDigitOf(prev, base) || !isDigitOf(at(q), base) {
				if badcheck {
					return 0, false
				}
				break scan
			}
		}
		prev = at(q)
		q++
		switch {
		case e == initE && toLowerASCII(prev) == expLetter:
			e = bufSize - 1
			buf = append(buf, prev)
			if c := at(q); c == '+' || c == '-' {
				prev = c
				buf = append(buf, c)
				q++
			}
			if at(q) == '0' {
				prev = '0'
				buf = append(buf, '0')
				q++
				for at(q) == '0' {
					q++
				}
			}
			base = 10
			continue
		case isRubySpace(prev):
			for q < len(s) && isRubySpace(s[q]) {
				q++
			}
			if q < len(s) {
				if badcheck {
					return 0, false
				}
				break scan
			}
		case prev == '.':
			dotSeen++
			if dotSeen > 1 {
				if badcheck {
					return 0, false
				}
				break scan
			}
		case !isDigitOf(prev, base):
			if badcheck {
				return 0, false
			}
			break scan
		}
		if len(buf) < e {
			buf = append(buf, prev)
		}
	}
	b := string(buf)
	if !badcheck && (strings.HasPrefix(b, "0x") || strings.HasPrefix(b, "0X")) {
		return 0, true
	}
	d, end = dtoaStrtod(b, 0)
	if badcheck {
		if end == 0 {
			return 0, false
		}
		for end < len(b) && isRubySpace(b[end]) {
			end++
		}
		if end < len(b) {
			return 0, false
		}
	}
	return d, true
}

func toLowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// dtoaStrtod ports Ruby's missing/dtoa.c strtod on s from index start: the
// value and the index where parsing stopped (start when nothing parsed).
// Ruby's version reads hexadecimal floats, stops before a "." that no digit
// follows, has no inf/nan, and ignores fraction digits past the 60th
// significant one; the remaining digits are converted with correct
// rounding, as dtoa does.
func dtoaStrtod(s string, start int) (float64, int) {
	at := func(i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	i := start
	neg := false
	for {
		c := at(i)
		switch c {
		case '-', '+':
			neg = c == '-'
			i++
			if at(i) == 0 {
				return 0, start
			}
		case 0:
			return 0, start
		case '\t', '\n', '\v', '\f', '\r', ' ':
			i++
			continue
		}
		break
	}
	sign := func(f float64) float64 {
		if neg {
			return -f
		}
		return f
	}
	nz0 := false
	if at(i) == '0' {
		if c := at(i + 1); c == 'x' || c == 'X' {
			return hexStrtod(s, i+1, start, sign)
		}
		nz0 = true
		i++
		for at(i) == '0' {
			i++
		}
		if at(i) == 0 {
			return sign(0), i
		}
	}
	var digits []byte
	nd := 0
	for c := at(i); isDecDigit(c); c = at(i) {
		digits = append(digits, c)
		nd++
		i++
	}
	nf, nz := 0, 0
	if at(i) == '.' {
		i++
		if isDecDigit(at(i)) {
			if nd == 0 {
				for at(i) == '0' {
					nz++
					i++
				}
				if c := at(i); c > '0' && c <= '9' {
					nf += nz
					nz = 0
				} else {
					goto digDone
				}
			}
			for c := at(i); isDecDigit(c); c = at(i) {
				i++
				nz++
				if nd > 15*4 {
					continue
				}
				if c != '0' {
					nf += nz
					for k := 1; k < nz; k++ {
						digits = append(digits, '0')
						nd++
					}
					digits = append(digits, c)
					nd++
					nz = 0
				}
			}
		}
	}
digDone:
	exp := 0
	if c := at(i); c == 'e' || c == 'E' {
		if nd == 0 && nz == 0 && !nz0 {
			return 0, start
		}
		save := i
		esign := false
		i++
		switch at(i) {
		case '-':
			esign = true
			i++
		case '+':
			i++
		}
		if isDecDigit(at(i)) {
			for at(i) == '0' {
				i++
			}
			if c := at(i); c > '0' && c <= '9' {
				s1 := i
				var l int64
				for ; isDecDigit(at(i)); i++ {
					if l < 1e9 {
						l = 10*l + int64(at(i)-'0')
					}
				}
				if i-s1 > 8 || l > 19999 {
					exp = 19999
				} else {
					exp = int(l)
				}
				if esign {
					exp = -exp
				}
			}
		} else {
			i = save
		}
	}
	if nd == 0 {
		if nz == 0 && !nz0 {
			return 0, start
		}
		return sign(0), i
	}
	f, _ := strconv.ParseFloat(string(digits)+"e"+strconv.Itoa(exp-nf), 64)
	return sign(f), i
}

// hexStrtod is the "0x" branch of dtoa.c strtod; x is the index of the "x".
func hexStrtod(s string, x, start int, sign func(float64) float64) (float64, int) {
	at := func(i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	hexVal := func(c byte) (int, bool) {
		if c == 0 {
			return 0, false
		}
		d := digitValue(c)
		return d, d >= 0 && d < 16
	}
	adj, aadj := 0.0, 1.0
	nd0 := -4
	i := x + 1
	c := at(i)
	if _, ok := hexVal(c); c == 0 || (!ok && c != '.') {
		return 0, start
	}
	d, isHex := hexVal(c)
	if c == '0' {
		i++
		for at(i) == '0' {
			i++
		}
		if at(i) == 0 {
			return sign(0), i
		}
		d, isHex = hexVal(at(i))
	}
	if isHex {
		for {
			adj += aadj * float64(d)
			nd0 += 4
			aadj /= 16
			i++
			if d, isHex = hexVal(at(i)); !isHex {
				break
			}
		}
	}
	if at(i) == '.' {
		i++
		if d, ok := hexVal(at(i)); ok {
			_ = d
			if nd0 < 0 {
				for at(i) == '0' {
					i++
					nd0 -= 4
				}
			}
			for {
				d, ok := hexVal(at(i))
				if !ok {
					break
				}
				adj += aadj * float64(d)
				aadj /= 16
				if aadj == 0 {
					for i++; ; i++ {
						if _, ok := hexVal(at(i)); !ok {
							break
						}
					}
					break
				}
				i++
			}
		}
	}
	if c := at(i); c == 'p' || c == 'P' {
		i++
		dsign := 1
		switch at(i) {
		case '+':
			i++
		case '-':
			dsign = -1
			i++
		}
		if !isDecDigit(at(i)) {
			return 0, start
		}
		nd := 0
		for {
			nd = nd*10 + int(at(i)-'0')
			i++
			if nd+dsign*nd0 > 2095 {
				for isDecDigit(at(i)) {
					i++
				}
				break
			}
			if !isDecDigit(at(i)) {
				break
			}
		}
		nd0 += nd * dsign
	}
	return sign(math.Ldexp(adj, nd0)), i
}

// rubyStrToI is String#to_i (base 10): leading white space, a sign, an
// optional "0d" prefix, digits with single underscores between them; 0 when
// nothing parses.
func rubyStrToI(s string) *big.Int {
	i := 0
	for i < len(s) && isRubySpace(s[i]) {
		i++
	}
	neg := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
		if i >= len(s) {
			return new(big.Int)
		}
	}
	if len(s)-i > 1 && s[i] == '0' && (s[i+1] == 'd' || s[i+1] == 'D') {
		if len(s)-i <= 2 {
			return new(big.Int)
		}
		i += 2
	}
	var digits []byte
	underscores := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			underscores++
			if underscores >= 2 || len(digits) == 0 {
				break
			}
			continue
		}
		if !isDecDigit(c) {
			break
		}
		underscores = 0
		digits = append(digits, c)
	}
	n := new(big.Int)
	if len(digits) == 0 {
		return n
	}
	n.SetString(string(digits), 10)
	if neg {
		n.Neg(n)
	}
	return n
}

// unpackBase64 is String#unpack1('m'), the lenient decoder: characters
// outside the base64 alphabet are skipped, "=" ends the data, and a partial
// last group yields what it can. capacity is the size Ruby allocates for the
// result ((len+3)/4*3), which ObjectSpace.memsize_of reports.
func unpackBase64(s string) (out []byte, capacity int) {
	capacity = (len(s) + 3) / 4 * 3
	val := func(i int) int {
		if i >= len(s) {
			return -1
		}
		return b64Value(s[i])
	}
	i := 0
	a, b, c, d := -1, -1, 0, 0
	for i < len(s) {
		c = -1
		for a = val(i); a == -1 && i < len(s); a = val(i) {
			i++
		}
		if i >= len(s) {
			break
		}
		i++
		for b = val(i); b == -1 && i < len(s); b = val(i) {
			i++
		}
		if i >= len(s) {
			break
		}
		i++
		for c = val(i); c == -1 && i < len(s); c = val(i) {
			if s[i] == '=' {
				break
			}
			i++
		}
		if i >= len(s) || s[i] == '=' {
			break
		}
		i++
		for d = val(i); d == -1 && i < len(s); d = val(i) {
			if s[i] == '=' {
				break
			}
			i++
		}
		if i >= len(s) || s[i] == '=' {
			break
		}
		i++
		out = append(out, byte(a<<2|b>>4), byte(b<<4|c>>2), byte(c<<6|d))
		a = -1
	}
	if a != -1 && b != -1 {
		if c == -1 {
			out = append(out, byte(a<<2|b>>4))
		} else {
			out = append(out, byte(a<<2|b>>4), byte(b<<4|c>>2))
		}
	}
	return out, capacity
}

func b64Value(c byte) int {
	switch {
	case 'A' <= c && c <= 'Z':
		return int(c - 'A')
	case 'a' <= c && c <= 'z':
		return int(c-'a') + 26
	case '0' <= c && c <= '9':
		return int(c-'0') + 52
	case c == '+':
		return 62
	case c == '/':
		return 63
	}
	return -1
}
