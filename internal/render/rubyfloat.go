package render

import (
	"math"
	"strconv"
	"strings"
)

// rubyFloat reproduces Ruby's Float#to_s: the shortest decimal that
// round-trips, fixed notation while 1e-4 <= |f| < 1e15, otherwise
// d.ddde+XX with at least two exponent digits, always with a fraction.
func rubyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	// digits and decimal point position: value = 0.DIGITS * 10^decpt.
	e := strconv.FormatFloat(math.Abs(f), 'e', -1, 64) // d.ddde±XX
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	decpt := x + 1
	var sb strings.Builder
	if f < 0 {
		sb.WriteByte('-')
	}
	switch {
	case decpt > 0 && decpt <= 15:
		if len(digits) <= decpt {
			sb.WriteString(digits)
			sb.WriteString(strings.Repeat("0", decpt-len(digits)))
			sb.WriteString(".0")
		} else {
			sb.WriteString(digits[:decpt])
			sb.WriteByte('.')
			sb.WriteString(digits[decpt:])
		}
	case decpt <= 0 && decpt > -4:
		sb.WriteString("0.")
		sb.WriteString(strings.Repeat("0", -decpt))
		sb.WriteString(digits)
	default:
		sb.WriteString(digits[:1])
		sb.WriteByte('.')
		if len(digits) > 1 {
			sb.WriteString(digits[1:])
		} else {
			sb.WriteByte('0')
		}
		sb.WriteByte('e')
		ex := decpt - 1
		if ex < 0 {
			sb.WriteByte('-')
			ex = -ex
		} else {
			sb.WriteByte('+')
		}
		if ex < 10 {
			sb.WriteByte('0')
		}
		sb.WriteString(strconv.Itoa(ex))
	}
	return sb.String()
}
