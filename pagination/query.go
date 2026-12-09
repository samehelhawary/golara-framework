package pagination

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Param is one named value: a query string parameter or a cursor
// parameter. Ordered slices of Param keep the order of PHP arrays.
type Param struct {
	Key   string
	Value any
}

// buildQuery encodes params like the source framework's Arr::query
// (http_build_query with RFC 3986 encoding): nil values are skipped,
// booleans become 1 and 0, and slices and maps use key[index] names.
func buildQuery(params []Param) string {
	var b strings.Builder
	for _, p := range params {
		appendQuery(&b, p.Key, p.Value)
	}
	return b.String()
}

func appendQuery(b *strings.Builder, key string, v any) {
	writePair := func(s string) {
		if b.Len() > 0 {
			b.WriteByte('&')
		}
		b.WriteString(rawURLEncode(key))
		b.WriteByte('=')
		b.WriteString(rawURLEncode(s))
	}
	switch x := v.(type) {
	case nil:
	case []Param:
		for _, p := range x {
			appendQuery(b, key+"["+p.Key+"]", p.Value)
		}
	case []any:
		for i, e := range x {
			appendQuery(b, key+"["+strconv.Itoa(i)+"]", e)
		}
	case []string:
		for i, e := range x {
			appendQuery(b, key+"["+strconv.Itoa(i)+"]", e)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			appendQuery(b, key+"["+k+"]", x[k])
		}
	case map[string]string:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			appendQuery(b, key+"["+k+"]", x[k])
		}
	default:
		writePair(scalarString(v))
	}
}

// scalarString converts a scalar the way PHP casts it to a string.
func scalarString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "1"
		}
		return "0"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return phpFloatString(x)
	case float32:
		return phpFloatString(float64(x))
	case []byte:
		return string(x)
	case time.Time:
		return x.Format(time.DateTime)
	case fmt.Stringer:
		return x.String()
	}
	return fmt.Sprint(v)
}

func phpFloatString(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatFloat(f, 'f', 0, 64)
	}
	s := strconv.FormatFloat(f, 'G', 14, 64)
	if mant, exp, ok := strings.Cut(s, "E"); ok && !strings.Contains(mant, ".") {
		s = mant + ".0E" + exp // PHP writes 1.0E+20
	}
	return s
}

// rawURLEncode is PHP's rawurlencode: everything but A-Z a-z 0-9 - _ . ~
// is percent-encoded with upper-case hex digits.
func rawURLEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

// setParam sets key in params, replacing an existing value in place.
func setParam(params []Param, key string, value any) []Param {
	for i := range params {
		if params[i].Key == key {
			params[i].Value = value
			return params
		}
	}
	return append(params, Param{Key: key, Value: value})
}
