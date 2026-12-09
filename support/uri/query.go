package uri

import (
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
)

// Query is an ordered, nested query map. Each value is either a string or a
// nested Query; lists are Queries whose keys are "0", "1", ... in order. The
// zero value is an empty query ready to use.
type Query struct {
	keys []string
	vals []any
}

// Q builds a Query from alternating keys and values. Keys are stored as
// given; [URI.WithQuery] and friends read them as dot paths, so
// Q("user.name", "x") sets user[name]. Values may be strings, numbers,
// bools, nil (skipped when encoded), fmt.Stringers, Queries, slices of those
// or map[string]any / map[string]string (inserted in sorted key order).
//
// Q panics if kv has an odd length or a key is not a string: both are
// programming errors.
func Q(kv ...any) Query {
	if len(kv)%2 != 0 {
		panic("uri.Q: odd number of arguments")
	}
	var q Query
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			panic(fmt.Sprintf("uri.Q: key %d is %T, not string", i/2, kv[i]))
		}
		q.Set(k, kv[i+1])
	}
	return q
}

// Len returns the number of top-level keys.
func (q Query) Len() int { return len(q.keys) }

// Keys returns the top-level keys in order.
func (q Query) Keys() []string { return slices.Clone(q.keys) }

// All iterates over the top-level entries in order. Values are strings,
// nested Queries or nil.
func (q Query) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for i, k := range q.keys {
			if !yield(k, q.vals[i]) {
				return
			}
		}
	}
}

// Get returns the value at a dot path. A literal key containing dots takes
// precedence over the nested path.
func (q Query) Get(key string) (any, bool) {
	if i := q.index(key); i >= 0 {
		return q.vals[i], true
	}
	cur := any(q)
	for seg := range strings.SplitSeq(key, ".") {
		sub, ok := cur.(Query)
		if !ok {
			return nil, false
		}
		i := sub.index(seg)
		if i < 0 {
			return nil, false
		}
		cur = sub.vals[i]
	}
	return cur, true
}

// IsList reports whether the keys are exactly "0", "1", ... in order.
func (q Query) IsList() bool {
	for i, k := range q.keys {
		if k != strconv.Itoa(i) {
			return false
		}
	}
	return true
}

// Set stores v under the literal key, replacing an existing value in place.
// Dots are not interpreted here; the [URI] query methods read keys as dot
// paths when they merge a Query into a URI.
func (q *Query) Set(key string, v any) { q.put(key, normalize(v)) }

// setPath stores v at a dot path, creating intermediate maps as needed and
// replacing a scalar that is in the way.

func (q *Query) setPath(path []string, v any) {
	if len(path) == 1 {
		q.put(path[0], v)
		return
	}
	i := q.index(path[0])
	if i < 0 {
		q.keys = append(q.keys, path[0])
		q.vals = append(q.vals, nil)
		i = len(q.keys) - 1
	}
	sub, _ := q.vals[i].(Query)
	sub.setPath(path[1:], v)
	q.vals[i] = sub
}

// Delete removes the value at the dot path key; a literal key containing dots
// takes precedence over the nested path.
func (q *Query) Delete(key string) {
	if i := q.index(key); i >= 0 {
		q.removeAt(i)
		return
	}
	q.deletePath(strings.Split(key, "."))
}

func (q *Query) deletePath(path []string) {
	i := q.index(path[0])
	if i < 0 {
		return
	}
	if len(path) == 1 {
		q.removeAt(i)
		return
	}
	if sub, ok := q.vals[i].(Query); ok {
		sub.deletePath(path[1:])
		q.vals[i] = sub
	}
}

// Clone returns a deep copy.
func (q Query) Clone() Query {
	c := Query{keys: slices.Clone(q.keys), vals: make([]any, len(q.vals))}
	for i, v := range q.vals {
		if sub, ok := v.(Query); ok {
			v = sub.Clone()
		}
		c.vals[i] = v
	}
	return c
}

// Encode renders the query with bracket notation and RFC 3986 percent
// encoding. Nil values and empty nested queries are skipped.
func (q Query) Encode() string {
	var b strings.Builder
	q.encode(&b, "")
	return b.String()
}

func (q Query) encode(b *strings.Builder, prefix string) {
	for i, k := range q.keys {
		name := k
		if prefix != "" {
			name = prefix + "[" + k + "]"
		}
		switch v := q.vals[i].(type) {
		case Query:
			v.encode(b, name)
		case string:
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(rawURLEncode(name))
			b.WriteByte('=')
			b.WriteString(rawURLEncode(v))
		}
	}
}

func (q Query) index(key string) int {
	for i, k := range q.keys {
		if k == key {
			return i
		}
	}
	return -1
}

func (q *Query) put(key string, v any) {
	if i := q.index(key); i >= 0 {
		q.vals[i] = v
		return
	}
	q.keys = append(q.keys, key)
	q.vals = append(q.vals, v)
}

func (q *Query) removeAt(i int) {
	q.keys = slices.Delete(q.keys, i, i+1)
	q.vals = slices.Delete(q.vals, i, i+1)
}

// nextIndex returns one more than the largest non-negative integer key.
func (q Query) nextIndex() int {
	next := 0
	for _, k := range q.keys {
		if n, err := strconv.Atoi(k); err == nil && n >= next {
			next = n + 1
		}
	}
	return next
}

func (q *Query) appendValue(v any) {
	q.keys = append(q.keys, strconv.Itoa(q.nextIndex()))
	q.vals = append(q.vals, v)
}

// normalize converts an input value to the stored form: string, Query or nil.
func normalize(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		return x
	case Query:
		return x.Clone()
	case bool:
		if x {
			return "1"
		}
		return "0"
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
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case fmt.Stringer:
		return x.String()
	case []any:
		return listOf(x)
	case []string:
		return listOf(x)
	case []int:
		return listOf(x)
	case []int64:
		return listOf(x)
	case []float64:
		return listOf(x)
	case []bool:
		return listOf(x)
	case []Query:
		return listOf(x)
	case map[string]any:
		return mapOf(x)
	case map[string]string:
		return mapOf(x)
	default:
		return fmt.Sprint(x)
	}
}

func listOf[T any](items []T) Query {
	q := Query{keys: make([]string, len(items)), vals: make([]any, len(items))}
	for i, it := range items {
		q.keys[i] = strconv.Itoa(i)
		q.vals[i] = normalize(it)
	}
	return q
}

func mapOf[T any](m map[string]T) Query {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	q := Query{keys: keys, vals: make([]any, len(keys))}
	for i, k := range keys {
		q.vals[i] = normalize(m[k])
	}
	return q
}

// parseQuery decodes a raw query string with bracket notation. Unlike the PHP
// built-in, dots and spaces in names are kept, and a name without "=" gets an
// empty value.
func parseQuery(raw string) Query {
	var q Query
	for pair := range strings.SplitSeq(raw, "&") {
		if pair == "" {
			continue
		}
		name, value, _ := strings.Cut(pair, "=")
		name, value = rawURLDecode(name), rawURLDecode(value)
		base, segs := splitName(name)
		if base == "" {
			continue
		}
		insert(&q, base, segs, value)
	}
	return q
}

// splitName splits "a[b][]" into "a" and ["b", ""]. A name whose first
// bracket is never closed is used literally.
func splitName(name string) (string, []string) {
	open := strings.IndexByte(name, '[')
	if open <= 0 {
		return name, nil
	}
	if strings.IndexByte(name[open:], ']') < 0 {
		return name, nil
	}
	base, rest := name[:open], name[open:]
	var segs []string
	for len(rest) > 0 && rest[0] == '[' {
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			break
		}
		segs = append(segs, rest[1:end])
		rest = rest[end+1:]
	}
	return base, segs
}

func insert(q *Query, key string, segs []string, value string) {
	if len(segs) == 0 {
		q.put(key, value)
		return
	}
	i := q.index(key)
	if i < 0 {
		q.keys = append(q.keys, key)
		q.vals = append(q.vals, Query{})
		i = len(q.keys) - 1
	}
	sub, ok := q.vals[i].(Query)
	if !ok {
		sub = Query{}
	}
	next := segs[0]
	if next == "" {
		next = strconv.Itoa(sub.nextIndex())
	}
	insert(&sub, next, segs[1:], value)
	q.vals[i] = sub
}

const upperHex = "0123456789ABCDEF"

func isUnreserved(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' ||
		c == '-' || c == '_' || c == '.' || c == '~'
}

// rawURLEncode percent-encodes everything except RFC 3986 unreserved bytes.
func rawURLEncode(s string) string {
	n := 0
	for i := range len(s) {
		if !isUnreserved(s[i]) {
			n++
		}
	}
	if n == 0 {
		return s
	}
	b := make([]byte, 0, len(s)+2*n)
	for i := range len(s) {
		c := s[i]
		if isUnreserved(c) {
			b = append(b, c)
			continue
		}
		b = append(b, '%', upperHex[c>>4], upperHex[c&15])
	}
	return string(b)
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// rawURLDecode decodes %XX escapes; '+' is kept and malformed escapes are
// copied through unchanged.
func rawURLDecode(s string) string {
	i := strings.IndexByte(s, '%')
	if i < 0 {
		return s
	}
	b := make([]byte, 0, len(s))
	b = append(b, s[:i]...)
	for ; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) {
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if ok1 && ok2 {
				b = append(b, hi<<4|lo)
				i += 2
				continue
			}
		}
		b = append(b, c)
	}
	return string(b)
}
