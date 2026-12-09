package translation

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// MessageSelector picks the plural form of a translation line, the source
// framework's MessageSelector. A line holds forms separated by "|"; a form
// may start with an exact condition ("{0}", "{1.5}") or an interval
// ("[1,19]", "[20,*]", "[*,-1]"):
//
//	"{0} There are none|[1,19] There are some|[20,*] There are many"
//	"apple|apples"
//
// Without a matching condition, the locale's plural rule picks the form.
type MessageSelector struct{}

var (
	conditionRe = regexp.MustCompile(`(?s)^\s*[\{\[]\s*([-?\d|*,\.*]*)\s*[\}\]](.*)`)
	stripRe     = regexp.MustCompile(`^\s*[\{\[]\s*[-?\d|*,\.*]*\s*[\}\]]`)
)

// Choose returns the form of line for number in locale.
func (MessageSelector) Choose(line string, number float64, locale string) string {
	segments := strings.Split(line, "|")
	if v, ok := extract(segments, number); ok {
		return strings.TrimSpace(v)
	}
	for i, s := range segments {
		segments[i] = stripRe.ReplaceAllString(s, "")
	}
	idx := PluralIndex(locale, number)
	if len(segments) == 1 || idx >= len(segments) {
		return segments[0]
	}
	return segments[idx]
}

func extract(segments []string, number float64) (string, bool) {
	for _, part := range segments {
		if v, ok := extractFromString(part, number); ok {
			return v, true
		}
	}
	return "", false
}

func extractFromString(part string, number float64) (string, bool) {
	m := conditionRe.FindStringSubmatch(part)
	if len(m) != 3 {
		return "", false
	}
	condition, value := m[1], m[2]
	if from, to, ok := strings.Cut(condition, ","); ok {
		switch {
		case to == "*" && compare(number, from) >= 0:
			return value, true
		case from == "*" && compare(number, to) <= 0:
			return value, true
		case compare(number, from) >= 0 && compare(number, to) <= 0:
			return value, true
		}
	}
	if compare(number, condition) == 0 {
		return value, true
	}
	return "", false
}

// compare compares number with s the way PHP 8 compares a number with a
// string: numerically when s is numeric, otherwise as strings.
func compare(number float64, s string) int {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		switch {
		case number < f:
			return -1
		case number > f:
			return 1
		}
		return 0
	}
	return strings.Compare(formatNumber(number), s)
}

// formatNumber formats a number the way PHP converts it to a string.
func formatNumber(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// PluralIndex returns the index of the plural form for number in locale,
// the source framework's MessageSelector::getPluralIndex. Unknown locales
// use form 0.
func PluralIndex(locale string, number float64) int {
	rule, ok := pluralRules[locale]
	if !ok {
		return 0
	}
	return rule(math.Abs(number))
}

// mod returns (int)n % m, PHP's integer modulo of a truncated number.
func mod(n float64, m int64) int64 { return int64(n) % m }

func ruleNone(float64) int { return 0 }

func ruleOneOther(n float64) int {
	if n == 1 {
		return 0
	}
	return 1
}

func ruleZeroOneOther(n float64) int {
	if n == 0 || n == 1 {
		return 0
	}
	return 1
}

func ruleSlavic(n float64) int {
	switch m10, m100 := mod(n, 10), mod(n, 100); {
	case m10 == 1 && m100 != 11:
		return 0
	case m10 >= 2 && m10 <= 4 && (m100 < 10 || m100 >= 20):
		return 1
	}
	return 2
}

func ruleCzech(n float64) int {
	switch {
	case n == 1:
		return 0
	case n >= 2 && n <= 4:
		return 1
	}
	return 2
}

func ruleIrish(n float64) int {
	switch n {
	case 1:
		return 0
	case 2:
		return 1
	}
	return 2
}

func ruleLithuanian(n float64) int {
	switch m10, m100 := mod(n, 10), mod(n, 100); {
	case m10 == 1 && m100 != 11:
		return 0
	case m10 >= 2 && (m100 < 10 || m100 >= 20):
		return 1
	}
	return 2
}

func ruleSlovenian(n float64) int {
	switch mod(n, 100) {
	case 1:
		return 0
	case 2:
		return 1
	case 3, 4:
		return 2
	}
	return 3
}

func ruleMacedonian(n float64) int {
	if mod(n, 10) == 1 {
		return 0
	}
	return 1
}

func ruleMaltese(n float64) int {
	m100 := mod(n, 100)
	switch {
	case n == 1:
		return 0
	case n == 0 || (m100 > 1 && m100 < 11):
		return 1
	case m100 > 10 && m100 < 20:
		return 2
	}
	return 3
}

func ruleLatvian(n float64) int {
	switch {
	case n == 0:
		return 0
	case mod(n, 10) == 1 && mod(n, 100) != 11:
		return 1
	}
	return 2
}

func rulePolish(n float64) int {
	m10, m100 := mod(n, 10), mod(n, 100)
	switch {
	case n == 1:
		return 0
	case m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14):
		return 1
	}
	return 2
}

func ruleWelsh(n float64) int {
	switch n {
	case 1:
		return 0
	case 2:
		return 1
	case 8, 11:
		return 2
	}
	return 3
}

func ruleRomanian(n float64) int {
	m100 := mod(n, 100)
	switch {
	case n == 1:
		return 0
	case n == 0 || (m100 > 0 && m100 < 20):
		return 1
	}
	return 2
}

func ruleArabic(n float64) int {
	m100 := mod(n, 100)
	switch {
	case n == 0:
		return 0
	case n == 1:
		return 1
	case n == 2:
		return 2
	case m100 >= 3 && m100 <= 10:
		return 3
	case m100 >= 11 && m100 <= 99:
		return 4
	}
	return 5
}
