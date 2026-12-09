package validation

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/http"
)

// This file holds the value semantics the built-in rules share: the source
// framework runs on PHP's loose typing (is_numeric, ==, string casts), so
// these helpers reproduce it for Go values decoded from requests (string,
// float64, bool, nil, []any, map[string]any) and for Go ints and files.

// ruleArgsOf returns the arguments of a rule on another attribute, for rules
// that read their neighbours (date rules read date_format, dimensions reads
// image and mimes). The engine replaces it; without it, the rule behaves as
// if the other rule were absent.
var ruleArgsOf = func(v *Value, attribute, rule string) ([]string, bool) {
	r, ok := v.scope.(*Result)
	if !ok {
		return nil, false
	}
	st, ok := r.index[attribute]
	if !ok || st.removed {
		return nil, false
	}
	for _, cr := range st.rules {
		if cr.name == rule {
			return cr.params.Args, true
		}
	}
	return nil, false
}

func init() { sizeTypeOf = sizeType }

// numericRules are the rules that make size rules compare numbers.
var numericRules = []string{"numeric", "integer", "decimal"}

// hasNumericRule reports whether size rules treat the value as a number:
// the attribute has a numeric rule, or (as the source's shouldBeNumeric
// does) a gt/gte/lt/lte rule with a numeric value.
func hasNumericRule(v *Value) bool {
	if v.HasRule(numericRules...) {
		return true
	}
	return isNumeric(v.Value) && v.HasRule("gt", "gte", "lt", "lte")
}

// sizeType returns the kind of size a value has: "numeric", "file", "array"
// or "string", as the source's getSize decides it.
func sizeType(v *Value) string {
	switch {
	case isNumeric(v.Value) && hasNumericRule(v):
		return "numeric"
	case isArray(v.Value):
		return "array"
	}
	if _, ok := v.Value.(*http.UploadedFile); ok {
		return "file"
	}
	return "string"
}

// sizeOf returns the size of the value: the number itself, the element
// count, the file size in kilobytes or the string length in characters.
func sizeOf(v *Value) (*big.Rat, bool) {
	return sizeOfAs(v, v.Value)
}

func sizeOfAs(v *Value, value any) (*big.Rat, bool) {
	switch {
	case isNumeric(value) && hasNumericRule(v):
		return parseNumber(trimNumber(value))
	case isArray(value):
		return new(big.Rat).SetInt64(int64(arrayLen(value))), true
	}
	if f, ok := value.(*http.UploadedFile); ok {
		return new(big.Rat).SetFrac64(f.Size(), 1024), true
	}
	if value == nil {
		return new(big.Rat), true
	}
	return new(big.Rat).SetInt64(int64(utf8.RuneCountInString(phpString(value)))), true
}

// parseNumber parses a decimal or scientific number exactly. Exponents
// beyond ±1000 are refused, as the source refuses them (MathException), so
// "1e999999" cannot make the comparison allocate huge numbers.
func parseNumber(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exp, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || exp > 1000 || exp < -1000 {
			return nil, false
		}
	}
	r, ok := new(big.Rat).SetString(strings.TrimPrefix(s, "+"))
	return r, ok
}

// numberArg parses a rule argument as a number.
func numberArg(s string) (*big.Rat, bool) { return parseNumber(strings.TrimSpace(s)) }

// trimNumber is the source's trim(): strings are trimmed, other values cast.
func trimNumber(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return phpString(v)
}

// isNumeric is the source's isNumeric: PHP's is_numeric, except strings
// containing a vertical tab or form feed.
func isNumeric(v any) bool {
	switch t := v.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case float32:
		return !math.IsNaN(float64(t)) && !math.IsInf(float64(t), 0)
	case float64:
		return !math.IsNaN(t) && !math.IsInf(t, 0)
	case string:
		return !strings.ContainsAny(t, "\v\f") && isNumericString(t)
	}
	return false
}

// isNumericString is PHP 8's is_numeric for strings: optional surrounding
// whitespace, a sign, digits with an optional decimal point, and an
// optional exponent.
func isNumericString(s string) bool {
	const ws = " \t\n\r\v\f"
	s = strings.Trim(s, ws)
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(s)
}

// isInt reports whether v is an integer type, or a float64 holding a whole
// number: request JSON decodes every number to float64, where PHP would
// decode 5 to an int.
func isInt(v any) bool {
	switch t := v.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case float64:
		return t == math.Trunc(t) && !math.IsInf(t, 0) && math.Abs(t) < 1<<63
	case float32:
		return float64(t) == math.Trunc(float64(t))
	}
	return false
}

// phpType is PHP's gettype for Go values.
func phpType(v any) string {
	switch v.(type) {
	case nil:
		return "NULL"
	case bool:
		return "boolean"
	case string:
		return "string"
	case []any, map[string]any, []string:
		return "array"
	case *http.UploadedFile:
		return "object"
	}
	if isInt(v) {
		return "integer"
	}
	if isNumeric(v) {
		return "double"
	}
	return "object"
}

func isArray(v any) bool {
	switch v.(type) {
	case []any, map[string]any, []string:
		return true
	}
	return false
}

func arrayLen(v any) int {
	switch t := v.(type) {
	case []any:
		return len(t)
	case map[string]any:
		return len(t)
	case []string:
		return len(t)
	}
	return 0
}

// arrayValues returns the elements of an array value; maps are returned in
// key order (Go maps have no order of their own).
func arrayValues(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out
	case map[string]any:
		keys := sortedKeys(t)
		out := make([]any, len(keys))
		for i, k := range keys {
			out[i] = t[k]
		}
		return out
	}
	return nil
}

// arrayKeys returns the keys of an array value as strings.
func arrayKeys(v any) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, len(t))
		for i := range t {
			out[i] = strconv.Itoa(i)
		}
		return out
	case []string:
		out := make([]string, len(t))
		for i := range t {
			out[i] = strconv.Itoa(i)
		}
		return out
	case map[string]any:
		return sortedKeys(t)
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// Numeric keys first in numeric order, as PHP lists them for decoded
	// form arrays, then the rest alphabetically.
	sortPHPKeys(keys)
	return keys
}

func sortPHPKeys(keys []string) {
	less := func(a, b string) bool {
		ai, aerr := strconv.Atoi(a)
		bi, berr := strconv.Atoi(b)
		switch {
		case aerr == nil && berr == nil:
			return ai < bi
		case aerr == nil:
			return true
		case berr == nil:
			return false
		}
		return a < b
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && less(keys[j], keys[j-1]); j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
}

// phpString is PHP's string cast for scalar values.
func phpString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "1"
		}
		return ""
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case int16:
		return strconv.FormatInt(int64(t), 10)
	case int8:
		return strconv.FormatInt(int64(t), 10)
	case uint:
		return strconv.FormatUint(uint64(t), 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case uint32:
		return strconv.FormatUint(uint64(t), 10)
	case uint16:
		return strconv.FormatUint(uint64(t), 10)
	case uint8:
		return strconv.FormatUint(uint64(t), 10)
	case float32:
		return formatFloat(float64(t))
	case float64:
		return formatFloat(t)
	case interface{ String() string }:
		return t.String()
	}
	return ""
}

// formatFloat formats a float as PHP's (string) cast does.
func formatFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "INF"
	case math.IsInf(f, -1):
		return "-INF"
	case math.IsNaN(f):
		return "NAN"
	}
	// (string) on a float uses PHP's precision ini (14 significant
	// digits), switching to exponent form like C's %G.
	g := strconv.FormatFloat(f, 'g', 14, 64)
	mant, exp, found := strings.Cut(g, "e")
	if !found {
		return g
	}
	if !strings.Contains(mant, ".") {
		mant += ".0"
	}
	return mant + "E" + exp[:1] + strings.TrimLeft(exp[1:], "0")
}

// isScalar reports whether v is a PHP scalar (string, number or bool).
func isScalar(v any) bool {
	switch v.(type) {
	case string, bool:
		return true
	}
	return isNumeric(v)
}

// looseEqual is PHP 8's == for the values requests carry.
func looseEqual(a, b any) bool {
	if a == nil || b == nil {
		if a == nil && b == nil {
			return true
		}
		other := a
		if a == nil {
			other = b
		}
		switch t := other.(type) {
		case string:
			return t == ""
		case bool:
			return !t
		}
		if isArray(other) {
			return arrayLen(other) == 0
		}
		if isNumeric(other) {
			r, _ := parseNumber(phpString(other))
			return r != nil && r.Sign() == 0
		}
		return false
	}
	if ab, ok := a.(bool); ok {
		return ab == truthy(b)
	}
	if bb, ok := b.(bool); ok {
		return bb == truthy(a)
	}
	if isArray(a) || isArray(b) {
		if !isArray(a) || !isArray(b) || arrayLen(a) != arrayLen(b) {
			return false
		}
		ak, bk := arrayKeys(a), arrayKeys(b)
		av, bv := arrayValues(a), arrayValues(b)
		for i := range ak {
			if ak[i] != bk[i] || !looseEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	}
	as, aStr := a.(string)
	bs, bStr := b.(string)
	switch {
	case aStr && bStr:
		if isNumericString(as) && isNumericString(bs) {
			return numbersEqual(as, bs)
		}
		return as == bs
	case aStr || bStr:
		// number vs string: numeric strings compare as numbers, others as
		// strings (PHP 8).
		s, n := as, b
		if bStr {
			s, n = bs, a
		}
		if num, ok := goNum(n); ok && isNumericString(s) {
			return numberEqualsString(num, s)
		}
		return s == phpString(n)
	}
	if x, ok := goNum(a); ok {
		if y, ok := goNum(b); ok {
			return goNumbersEqual(x, y)
		}
	}
	return a == b
}

func numbersEqual(a, b string) bool {
	x, ok1 := parsePHPNum(a)
	y, ok2 := parsePHPNum(b)
	if !ok1 || !ok2 {
		return false
	}
	// zendi_smart_str_equals: integers that overflowed to the same side,
	// and equal infinities, compare as strings.
	if x.oflow != 0 && x.oflow == y.oflow && x.d == y.d {
		return a == b
	}
	if !x.isInt || !y.isInt {
		switch {
		case x.isInt && y.oflow != 0, y.isInt && x.oflow != 0:
			return false
		case !x.isInt && !y.isInt && x.d == y.d && math.IsInf(x.d, 0):
			return a == b
		}
		return x.float() == y.float()
	}
	return x.l == y.l
}

// phpNum is a number as PHP holds it: an int64, or a float64 (with oflow
// set to the sign when an integer string overflowed int64).
type phpNum struct {
	isInt bool
	l     int64
	d     float64
	oflow int
}

func (n phpNum) float() float64 {
	if n.isInt {
		return float64(n.l)
	}
	return n.d
}

var intStringRe = regexp.MustCompile(`^[+-]?[0-9]+$`)

// parsePHPNum is is_numeric_string_ex for a numeric string.
func parsePHPNum(s string) (phpNum, bool) {
	if !isNumericString(s) {
		return phpNum{}, false
	}
	t := strings.Trim(s, " \t\n\r\v\f")
	if intStringRe.MatchString(t) {
		if l, err := strconv.ParseInt(t, 10, 64); err == nil {
			return phpNum{isInt: true, l: l}, true
		}
		d, _ := strconv.ParseFloat(t, 64)
		sign := 1
		if t[0] == '-' {
			sign = -1
		}
		return phpNum{d: d, oflow: sign}, true
	}
	d, err := strconv.ParseFloat(t, 64)
	if err != nil && !math.IsInf(d, 0) {
		return phpNum{}, false
	}
	return phpNum{d: d}, true
}

// goNum converts a Go number to its PHP form.
func goNum(v any) (phpNum, bool) {
	switch t := v.(type) {
	case int:
		return phpNum{isInt: true, l: int64(t)}, true
	case int8:
		return phpNum{isInt: true, l: int64(t)}, true
	case int16:
		return phpNum{isInt: true, l: int64(t)}, true
	case int32:
		return phpNum{isInt: true, l: int64(t)}, true
	case int64:
		return phpNum{isInt: true, l: t}, true
	case uint, uint8, uint16, uint32, uint64:
		u, _ := strconv.ParseUint(phpString(t), 10, 64)
		if u > math.MaxInt64 {
			return phpNum{d: float64(u)}, true
		}
		return phpNum{isInt: true, l: int64(u)}, true //nolint:gosec // range checked above
	case float32:
		return phpNum{d: float64(t)}, true
	case float64:
		return phpNum{d: t}, true
	}
	return phpNum{}, false
}

// numberEqualsString is PHP 8's == between a number and a numeric string.
func numberEqualsString(n phpNum, s string) bool {
	x, ok := parsePHPNum(s)
	if !ok {
		return false
	}
	if n.isInt && x.isInt {
		return n.l == x.l
	}
	return n.float() == x.float()
}

// goNumbersEqual is PHP's == between two numbers.
func goNumbersEqual(a, b phpNum) bool {
	if a.isInt && b.isInt {
		return a.l == b.l
	}
	return a.float() == b.float()
}

// strictEqual is PHP's === for request values (see isInt for numbers).
func strictEqual(a, b any) bool {
	if phpType(a) != phpType(b) {
		return false
	}
	switch {
	case a == nil:
		return true
	case isArray(a):
		ak, bk := arrayKeys(a), arrayKeys(b)
		if len(ak) != len(bk) {
			return false
		}
		av, bv := arrayValues(a), arrayValues(b)
		for i := range ak {
			if ak[i] != bk[i] || !strictEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	case !isString(a):
		if x, ok := goNum(a); ok {
			y, _ := goNum(b)
			return goNumbersEqual(x, y)
		}
	}
	return a == b
}

func isString(v any) bool { _, ok := v.(string); return ok }

// truthy is PHP's boolean cast.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != "" && t != "0"
	}
	if isArray(v) {
		return arrayLen(v) > 0
	}
	if isNumeric(v) {
		r, _ := parseNumber(phpString(v))
		return r != nil && r.Sign() != 0
	}
	return true
}

// stringOrNumber returns the value as a string when it is a string or a
// number, the check many text rules start with.
func stringOrNumber(v any) (string, bool) {
	if s, ok := v.(string); ok {
		return s, true
	}
	if isNumeric(v) {
		return phpString(v), true
	}
	return "", false
}

// argInt parses an integer argument.
func argInt(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil
}
