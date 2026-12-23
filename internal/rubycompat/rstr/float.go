package rstr

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Float returns Float#to_s, which is also Float#inspect: the shortest decimal
// that round-trips, always with a fraction. It is in fixed notation from 1e-4
// up to 1e15, and up to 1e16 when the float is not a whole number, otherwise
// d.ddde+XX with at least two exponent digits.
func Float(f float64) string {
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
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	mant, exp, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e") // d.ddde±XX
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	decpt := x + 1 // value = 0.digits × 10^decpt
	switch {
	case decpt > 0 && decpt <= 16 && len(digits) > decpt:
		return sign + digits[:decpt] + "." + digits[decpt:]
	case decpt > 0 && decpt <= 15:
		return sign + digits + strings.Repeat("0", decpt-len(digits)) + ".0"
	case decpt <= 0 && decpt > -4:
		return sign + "0." + strings.Repeat("0", -decpt) + digits
	}
	frac := digits[1:]
	if frac == "" {
		frac = "0"
	}
	return fmt.Sprintf("%s%c.%se%+03d", sign, digits[0], frac, x)
}
