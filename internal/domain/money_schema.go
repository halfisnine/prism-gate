package domain

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MoneyJSONPattern expresses the same int64 bound as ParseMoney using only
// ECMAScript/RE2-compatible syntax, including shorter fractional prefixes.
func MoneyJSONPattern() string {
	whole := strconv.FormatInt(math.MaxInt64/MoneyScale, 10)
	lower := strconv.FormatInt(math.MaxInt64/MoneyScale-1, 10)
	fraction := fmt.Sprintf("%09d", math.MaxInt64%MoneyScale)
	lowerParts := []string{"0", "[1-9][0-9]{0," + strconv.Itoa(len(lower)-2) + "}"}
	lowerParts = append(lowerParts, boundedDigits(lower, false)...)
	return "^(?:(?:" + strings.Join(lowerParts, "|") + ")(?:\\.[0-9]{1,9})?|" + whole + "(?:\\.(?:" + strings.Join(boundedDigits(fraction, true), "|") + "))?)$"
}
func boundedDigits(bound string, fractional bool) []string {
	parts := []string{}
	for i, c := range []byte(bound) {
		low := byte('0')
		if !fractional && i == 0 {
			low = '1'
		}
		if c > low {
			digit := "[" + string(low) + "-" + string(c-1) + "]"
			if c-1 == low {
				digit = string(low)
			}
			tail := len(bound) - i - 1
			suffix := ""
			if tail > 0 {
				if fractional {
					suffix = fmt.Sprintf("[0-9]{0,%d}", tail)
				} else {
					suffix = fmt.Sprintf("[0-9]{%d}", tail)
				}
			}
			parts = append(parts, bound[:i]+digit+suffix)
		}
		if fractional {
			parts = append(parts, bound[:i+1])
		}
	}
	if !fractional {
		parts = append(parts, bound)
	}
	return parts
}
