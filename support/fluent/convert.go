package fluent

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
)

// String returns the attribute at key as a string. Numbers are formatted,
// booleans become "1" or "", nil and containers become "". def is used
// only when the key is missing.
func (f *Fluent) String(key, def string) string {
	v, ok := f.Lookup(key)
	if !ok {
		return def
	}
	s, _ := toString(v)
	return s
}

// StringStrict returns the attribute at key when it is a string or a
// number (formatted). ok is false otherwise, or when key is missing.
func (f *Fluent) StringStrict(key string) (string, bool) {
	v, found := f.Lookup(key)
	if !found {
		return "", false
	}
	switch v.(type) {
	case bool, nil:
		return "", false
	}
	return toString(v)
}

func toString(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return x, true
	case bool:
		if x {
			return "1", true
		}
		return "", true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), true
	case json.Number:
		return string(x), true
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x), true
	}
	return "", false
}

// Boolean returns the attribute at key as a bool: true for true, 1, "1",
// "true", "on" and "yes" (case-insensitive), false for anything else. def
// is used only when the key is missing.
func (f *Fluent) Boolean(key string, def bool) bool {
	v, ok := f.Lookup(key)
	if !ok {
		return def
	}
	b, valid := parseBool(v)
	return valid && b
}

// BooleanStrict parses the attribute at key as a bool, accepting also
// "0", "false", "off" and "no" for false. ok is false when the key is
// missing, blank or holds anything else.
func (f *Fluent) BooleanStrict(key string) (value, ok bool) {
	if f.IsNotFilled(key) {
		return false, false
	}
	return parseBool(f.Get(key))
}

func parseBool(v any) (value, ok bool) {
	if b, isBool := v.(bool); isBool {
		return b, true
	}
	s, isScalar := toString(v)
	if !isScalar {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "on", "yes":
		return true, true
	case "0", "false", "off", "no", "":
		return false, true
	}
	return false, false
}

// Integer returns the attribute at key cast to an int the way PHP casts:
// numeric strings are read up to the first invalid character ("1ab" is 1,
// "12.9" is 12), booleans are 0 or 1, and anything unreadable is 0. def is
// used only when the key is missing.
func (f *Fluent) Integer(key string, def int) int {
	v, ok := f.Lookup(key)
	if !ok {
		return def
	}
	return castInt(v)
}

// IntegerStrict returns the attribute at key when it is an integer or a
// string holding only a decimal integer (surrounding whitespace and a sign
// allowed, leading zeros not). Booleans are rejected.
func (f *Fluent) IntegerStrict(key string) (int, bool) {
	v, found := f.Lookup(key)
	if !found {
		return 0, false
	}
	switch x := v.(type) {
	case bool, nil:
		return 0, false
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<62 {
			return int(x), true
		}
		return 0, false
	}
	s, isScalar := toString(v)
	if !isScalar {
		return 0, false
	}
	s = strings.TrimSpace(s)
	digits := strings.TrimLeft(s, "+-")
	if len(s)-len(digits) > 1 || digits == "" || (len(digits) > 1 && digits[0] == '0') {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// Float returns the attribute at key cast to a float64 the way PHP casts
// (see Integer). def is used only when the key is missing.
func (f *Fluent) Float(key string, def float64) float64 {
	v, ok := f.Lookup(key)
	if !ok {
		return def
	}
	return castFloat(v)
}

// FloatStrict returns the attribute at key when it is a number or a string
// holding only a finite decimal number (exponent allowed).
func (f *Fluent) FloatStrict(key string) (float64, bool) {
	v, found := f.Lookup(key)
	if !found {
		return 0, false
	}
	if _, isBool := v.(bool); isBool || v == nil {
		return 0, false
	}
	s, isScalar := toString(v)
	if !isScalar {
		return 0, false
	}
	s = strings.TrimSpace(s)
	if n := numericPrefix(s); n == 0 || n != len(s) {
		return 0, false
	}
	x, err := strconv.ParseFloat(s, 64)
	return x, err == nil && !math.IsInf(x, 0)
}

// Clamp returns the numeric attribute at key limited to [lo, hi]. A
// missing or non-numeric value is replaced by def before clamping.
func (f *Fluent) Clamp(key string, lo, hi, def float64) float64 {
	x, ok := f.FloatStrict(key)
	if !ok {
		x = def
	}
	return min(max(x, lo), hi)
}

// UUID parses the attribute at key. A missing or empty value returns
// uuid.Nil and no error.
func (f *Fluent) UUID(key string) (uuid.UUID, error) {
	s := f.String(key, "")
	if s == "" {
		return uuid.Nil, nil
	}
	return uuid.Parse(s)
}

// ULID parses the attribute at key, case-insensitively. A missing or empty
// value returns the zero ULID and no error.
func (f *Fluent) ULID(key string) (ulid.ULID, error) {
	s := f.String(key, "")
	if s == "" {
		return ulid.ULID{}, nil
	}
	return ulid.ParseStrict(strings.ToUpper(s))
}

func castInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		return int(x)
	}
	s, ok := toString(v)
	if !ok {
		return 0
	}
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	n := numericPrefix(s)
	if n == 0 {
		return 0
	}
	if i, err := strconv.Atoi(s[:n]); err == nil {
		return i
	}
	x, _ := strconv.ParseFloat(s[:n], 64)
	switch {
	case x >= math.MaxInt:
		return math.MaxInt
	case x <= math.MinInt:
		return math.MinInt
	}
	return int(x)
}

func castFloat(v any) float64 {
	if x, ok := v.(float64); ok {
		return x
	}
	s, ok := toString(v)
	if !ok {
		return 0
	}
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	x, _ := strconv.ParseFloat(s[:numericPrefix(s)], 64)
	return x
}

// numericPrefix returns the length of the longest prefix of s that is a
// decimal number: [+-]? (digits [. digits*] | . digits) [e [+-]? digits].
func numericPrefix(s string) int {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	intDigits := skipDigits(s, i)
	i += intDigits
	fracDigits := 0
	if i < len(s) && s[i] == '.' {
		fracDigits = skipDigits(s, i+1)
		if intDigits > 0 || fracDigits > 0 {
			i += 1 + fracDigits
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return 0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if d := skipDigits(s, j); d > 0 {
			i = j + d
		}
	}
	return i
}

func skipDigits(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] >= '0' && s[i+n] <= '9' {
		n++
	}
	return n
}
