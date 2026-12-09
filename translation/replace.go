package translation

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/support/str"
)

// makeReplacements applies args to line, the source framework's
// makeReplacements: TagFunc values replace "<key>...</key>" pairs, then
// every ":key", ":Key" and ":KEY" placeholder is replaced in one pass that
// prefers the longest placeholder and never rescans replaced text (PHP's
// strtr). Values are converted only when their placeholder occurs.
func (t *Translator) makeReplacements(line string, args Args) string {
	if len(args) == 0 {
		return line
	}
	var buf [8]string
	keys := buf[:0]
	for k := range args {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	hasPlain := false
	for _, k := range keys {
		if fn, ok := tagFunc(args[k]); ok {
			if strings.Contains(line, "<"+k+">") {
				line = replaceTag(line, k, fn)
			}
			continue
		}
		hasPlain = true
	}
	if !hasPlain || strings.IndexByte(line, ':') < 0 {
		return line
	}

	var b strings.Builder
	b.Grow(len(line) + 16)
	for i := 0; i < len(line); {
		j := strings.IndexByte(line[i:], ':')
		if j < 0 {
			b.WriteString(line[i:])
			break
		}
		b.WriteString(line[i : i+j])
		i += j
		rest := line[i+1:]
		bestLen, bestOrder, bestKey, bestMode := -1, -1, "", 0
		for ki, k := range keys {
			if _, isTag := tagFunc(args[k]); isTag {
				continue
			}
			// PHP assigns :Key, then :KEY, then :key, so for equal
			// placeholders the later assignment (and later key) wins.
			for mode := 0; mode < 3; mode++ {
				n, ok := matchVariant(rest, k, mode)
				if !ok {
					continue
				}
				order := ki*3 + mode
				if n > bestLen || (n == bestLen && order > bestOrder) {
					bestLen, bestOrder, bestKey, bestMode = n, order, k, mode
				}
			}
		}
		if bestLen < 0 {
			b.WriteByte(':')
			i++
			continue
		}
		v := t.stringify(args[bestKey])
		switch bestMode {
		case modeUcfirst:
			v = str.Ucfirst(v)
		case modeUpper:
			v = str.Upper(v)
		}
		b.WriteString(v)
		i += 1 + bestLen
	}
	return b.String()
}

const (
	modeUcfirst = iota
	modeUpper
	modeRaw
)

// matchVariant reports whether s starts with the placeholder variant of key
// (raw, first letter upper-cased, or upper-cased) and its byte length.
func matchVariant(s, key string, mode int) (int, bool) {
	switch mode {
	case modeRaw:
		return len(key), strings.HasPrefix(s, key)
	}
	if !isASCII(key) {
		v := str.Ucfirst(key)
		if mode == modeUpper {
			v = str.Upper(key)
		}
		return len(v), strings.HasPrefix(s, v)
	}
	if len(s) < len(key) {
		return 0, false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if mode == modeUpper || i == 0 {
			c = upperASCII(c)
		}
		if s[i] != c {
			return 0, false
		}
	}
	return len(key), true
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func upperASCII(c byte) byte {
	if c >= 'a' && c <= 'z' {
		return c - ('a' - 'A')
	}
	return c
}

// replaceTag replaces "<key>children</key>" pairs (non-greedy, within a
// line) with fn(children).
func replaceTag(line, key string, fn func(string) string) string {
	re := regexp.MustCompile("<" + regexp.QuoteMeta(key) + ">(.*?)</" + regexp.QuoteMeta(key) + ">")
	return re.ReplaceAllStringFunc(line, func(m string) string {
		return fn(re.FindStringSubmatch(m)[1])
	})
}

func tagFunc(v any) (func(string) string, bool) {
	switch f := v.(type) {
	case TagFunc:
		return f, true
	case func(string) string:
		return f, true
	}
	return nil, false
}

// stringify converts a replacement value to a string, the way PHP casts it.
func (t *Translator) stringify(v any) string {
	t.mu.RLock()
	handlers := t.stringables
	t.mu.RUnlock()
	for _, h := range handlers {
		if s, ok := h(v); ok {
			return s
		}
	}
	return toString(v)
}

func toString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "1"
		}
		return ""
	case int:
		return strconv.Itoa(x)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float32:
		return formatNumber(float64(x))
	case float64:
		return formatNumber(x)
	case fmt.Stringer:
		return x.String()
	case error:
		return x.Error()
	}
	return fmt.Sprint(v)
}

// lookup returns the value at a dotted item, the source framework's
// Arr::get: an exact key wins, then the dotted path is followed.
func lookup(m map[string]any, item string) (any, bool) {
	if v, ok := m[item]; ok {
		return v, true
	}
	if strings.IndexByte(item, '.') < 0 {
		return nil, false
	}
	var cur any = m
	for {
		seg, rest, more := strings.Cut(item, ".")
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(c) {
				return nil, false
			}
			cur = c[i]
		default:
			return nil, false
		}
		if !more {
			return cur, true
		}
		item = rest
	}
}

// cloneMap returns a shallow copy of m (an empty map for nil).
func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+1)
	maps.Copy(out, m)
	return out
}

// setPath sets a dotted path in m, copying the nested maps it passes
// through so catalogs shared with readers are never mutated.
func setPath(m map[string]any, path string, v any) {
	for {
		seg, rest, more := strings.Cut(path, ".")
		if !more {
			m[seg] = v
			return
		}
		next, _ := m[seg].(map[string]any)
		next = cloneMap(next)
		m[seg] = next
		m, path = next, rest
	}
}

// countOf returns the ":count" replacement and the numeric value for
// plural selection.
func countOf(number any) (any, float64) {
	switch x := number.(type) {
	case nil:
		return nil, 0
	case int:
		return x, float64(x)
	case int8:
		return x, float64(x)
	case int16:
		return x, float64(x)
	case int32:
		return x, float64(x)
	case int64:
		return x, float64(x)
	case uint:
		return x, float64(x)
	case uint8:
		return x, float64(x)
	case uint16:
		return x, float64(x)
	case uint32:
		return x, float64(x)
	case uint64:
		return x, float64(x)
	case float32:
		return x, float64(x)
	case float64:
		return x, x
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return x, 0
		}
		return x, f
	case []any:
		return len(x), float64(len(x))
	case []string:
		return len(x), float64(len(x))
	case map[string]any:
		return len(x), float64(len(x))
	case map[string]string:
		return len(x), float64(len(x))
	case interface{ Len() int }:
		return x.Len(), float64(x.Len())
	case interface{ Count() int }:
		return x.Count(), float64(x.Count())
	}
	return number, 0
}
