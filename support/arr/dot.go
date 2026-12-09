package arr

import (
	"maps"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// Accessible reports whether v is a container this package can walk.
func Accessible(v any) bool {
	switch v.(type) {
	case map[string]any, []any, *omap.Map[string, any]:
		return true
	}
	return false
}

// lookup returns the direct child key of container.
func lookup(container any, key string) (any, bool) {
	switch c := container.(type) {
	case map[string]any:
		v, ok := c[key]
		return v, ok
	case *omap.Map[string, any]:
		return c.Get(key)
	case []any:
		i, ok := index(key)
		if !ok || i >= len(c) {
			return nil, false
		}
		return c[i], true
	}
	return nil, false
}

func index(key string) (int, bool) {
	if key == "" || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	i, err := strconv.Atoi(key)
	return i, err == nil && i >= 0
}

// Exists reports whether key is a direct child of data. Dots are not
// interpreted.
func Exists(data any, key string) bool {
	_, ok := lookup(data, key)
	return ok
}

// Get returns the value at the dotted key and whether it was found. A
// present nil value counts as found.
func Get(data any, key string) (any, bool) {
	if !Accessible(data) {
		return nil, false
	}
	if v, ok := lookup(data, key); ok {
		return v, true
	}
	if !strings.Contains(key, ".") {
		return nil, false
	}
	cur := data
	for seg := range strings.SplitSeq(key, ".") {
		v, ok := lookup(cur, seg)
		if !ok {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

// GetOr returns the value at the dotted key, or def when it is missing.
func GetOr(data any, key string, def any) any {
	if v, ok := Get(data, key); ok {
		return v
	}
	return def
}

// GetOrElse is GetOr with a lazily computed default.
func GetOrElse(data any, key string, def func() any) any {
	if v, ok := Get(data, key); ok {
		return v
	}
	return def()
}

// Has reports whether every key is present. It is false for empty data or
// when no keys are given.
func Has(data any, keys ...string) bool {
	if len(keys) == 0 || isEmpty(data) {
		return false
	}
	for _, k := range keys {
		if _, ok := Get(data, k); !ok {
			return false
		}
	}
	return true
}

// HasAll is an alias of Has.
func HasAll(data any, keys ...string) bool { return Has(data, keys...) }

// HasAny reports whether at least one key is present.
func HasAny(data any, keys ...string) bool {
	if len(keys) == 0 || isEmpty(data) {
		return false
	}
	for _, k := range keys {
		if Has(data, k) {
			return true
		}
	}
	return false
}

func isEmpty(data any) bool {
	switch c := data.(type) {
	case map[string]any:
		return len(c) == 0
	case []any:
		return len(c) == 0
	case *omap.Map[string, any]:
		return c.Len() == 0
	}
	return true
}

// Set stores value at the dotted key, creating maps for missing or
// non-container intermediate segments, and returns m. An existing list
// index along the path is written in place; a list index one past the end
// appends.
func Set(m map[string]any, key string, value any) map[string]any {
	segs := strings.Split(key, ".")
	m[segs[0]] = setIn(m[segs[0]], segs[1:], value)
	return m
}

func setIn(cur any, segs []string, value any) any {
	if len(segs) == 0 {
		return value
	}
	seg, rest := segs[0], segs[1:]
	switch c := cur.(type) {
	case map[string]any:
		c[seg] = setIn(c[seg], rest, value)
		return c
	case *omap.Map[string, any]:
		old, _ := c.Get(seg)
		c.Set(seg, setIn(old, rest, value))
		return c
	case []any:
		if i, ok := index(seg); ok && i <= len(c) {
			if i == len(c) {
				return append(c, setIn(nil, rest, value))
			}
			c[i] = setIn(c[i], rest, value)
			return c
		}
	}
	return map[string]any{seg: setIn(nil, rest, value)}
}

// Add sets key to value when it is missing or nil, and returns m.
func Add(m map[string]any, key string, value any) map[string]any {
	if v, _ := Get(m, key); v == nil {
		Set(m, key, value)
	}
	return m
}

// Push appends values to the list at key, creating it when missing. It
// returns ErrType when the existing value is not a list.
func Push(m map[string]any, key string, values ...any) error {
	cur, ok := Get(m, key)
	if !ok || cur == nil {
		cur = []any{}
	}
	list, isList := cur.([]any)
	if !isList {
		return typeError(key, "an array", cur)
	}
	Set(m, key, append(list, values...))
	return nil
}

// Forget removes each dotted key from m. A key present verbatim at the top
// level is removed directly; otherwise the path is walked from the top.
// Removing a list element shifts the elements after it down.
func Forget(m map[string]any, keys ...string) {
	for _, key := range keys {
		if _, ok := m[key]; ok {
			delete(m, key)
			continue
		}
		segs := strings.Split(key, ".")
		if len(segs) < 2 {
			continue
		}
		child, ok := m[segs[0]]
		if !ok {
			continue
		}
		if next, changed := forgetIn(child, segs[1:]); changed {
			m[segs[0]] = next
		}
	}
}

func forgetIn(cur any, segs []string) (any, bool) {
	seg := segs[0]
	if len(segs) == 1 {
		switch c := cur.(type) {
		case map[string]any:
			_, ok := c[seg]
			delete(c, seg)
			return c, ok
		case *omap.Map[string, any]:
			return c, c.Delete(seg)
		case []any:
			if i, ok := index(seg); ok && i < len(c) {
				return append(c[:i:i], c[i+1:]...), true
			}
		}
		return cur, false
	}
	child, ok := lookup(cur, seg)
	if !ok || !Accessible(child) {
		return cur, false
	}
	next, changed := forgetIn(child, segs[1:])
	if !changed {
		return cur, false
	}
	switch c := cur.(type) {
	case map[string]any:
		c[seg] = next
	case *omap.Map[string, any]:
		c.Set(seg, next)
	case []any:
		i, _ := index(seg)
		c[i] = next
	}
	return cur, true
}

// Pull returns the value at key and removes it from m.
func Pull(m map[string]any, key string) (any, bool) {
	v, ok := Get(m, key)
	Forget(m, key)
	return v, ok
}

// Only returns the top-level entries of m whose keys are listed.
func Only(m map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return out
}

// Except returns a copy of m without the given dotted keys. m is not
// modified.
func Except(m map[string]any, keys ...string) map[string]any {
	out, _ := DeepClone(m).(map[string]any)
	Forget(out, keys...)
	return out
}

// DeepClone copies maps, ordered maps and lists recursively. Other values
// are copied as is.
func DeepClone(v any) any {
	switch c := v.(type) {
	case map[string]any:
		out := maps.Clone(c)
		for k, x := range out {
			out[k] = DeepClone(x)
		}
		return out
	case []any:
		out := make([]any, len(c))
		for i, x := range c {
			out[i] = DeepClone(x)
		}
		return out
	case *omap.Map[string, any]:
		out := omap.New[string, any](c.Len())
		for k, x := range c.All() {
			out.Set(k, DeepClone(x))
		}
		return out
	}
	return v
}

// Dot flattens nested containers into a single map with dotted keys.
// Empty containers are kept as leaf values.
func Dot(data any) map[string]any {
	return DotDepth(data, "", -1)
}

// DotDepth is Dot with a key prefix and a maximum depth; a negative depth
// means no limit and depth 0 returns the top level unchanged.
func DotDepth(data any, prepend string, depth int) map[string]any {
	out := make(map[string]any)
	dotInto(out, data, prepend, 0, depth)
	return out
}

func dotInto(out map[string]any, data any, prefix string, level, depth int) {
	each(data, func(k string, v any) {
		key := prefix + k
		if !isEmpty(v) && (depth < 0 || level < depth) {
			dotInto(out, v, key+".", level+1, depth)
			return
		}
		out[key] = v
	})
}

func each(data any, fn func(string, any)) {
	switch c := data.(type) {
	case map[string]any:
		for k, v := range c {
			fn(k, v)
		}
	case *omap.Map[string, any]:
		for k, v := range c.All() {
			fn(k, v)
		}
	case []any:
		for i, v := range c {
			fn(strconv.Itoa(i), v)
		}
	}
}

// Undot expands a map with dotted keys into nested maps. Maps whose keys
// are exactly "0".."n-1" become lists, as PHP lists would.
func Undot(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		Set(out, k, v)
	}
	for k, v := range out {
		out[k] = listify(v)
	}
	return out
}

func listify(v any) any {
	c, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for k, x := range c {
		c[k] = listify(x)
	}
	list := make([]any, len(c))
	for k, x := range c {
		i, ok := index(k)
		if !ok || i >= len(c) {
			return c
		}
		list[i] = x
	}
	return list
}

// Wrap returns v as a list: nil becomes an empty list and a list is
// returned unchanged.
func Wrap(v any) []any {
	switch c := v.(type) {
	case nil:
		return []any{}
	case []any:
		return c
	}
	return []any{v}
}

// IsList reports whether v is a list ([]any).
func IsList(v any) bool {
	_, ok := v.([]any)
	return ok
}

// IsAssoc reports whether v is a keyed container (a map or ordered map).
func IsAssoc(v any) bool {
	switch v.(type) {
	case map[string]any, *omap.Map[string, any]:
		return true
	}
	return false
}

// Pluck returns the value at the dotted path from each item. A "*"
// segment fans out over every child of a container, giving a list.
func Pluck(items []any, path string) []any {
	segs := strings.Split(path, ".")
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = pathGet(it, segs)
	}
	return out
}

// pathGet resolves segs against data, expanding "*" wildcards; missing
// values resolve to nil.
func pathGet(data any, segs []string) any {
	for i, seg := range segs {
		if seg == "*" && Accessible(data) {
			var out []any
			each(data, func(_ string, v any) { out = append(out, pathGet(v, segs[i+1:])) })
			if out == nil {
				out = []any{}
			}
			return out
		}
		v, ok := lookup(data, seg)
		if !ok {
			return nil
		}
		data = v
	}
	return data
}

// PluckKeyed returns the value at valuePath from each item, keyed by the
// string form of the value at keyPath. Later items win on key collisions.
func PluckKeyed(items []any, valuePath, keyPath string) map[string]any {
	vsegs, ksegs := strings.Split(valuePath, "."), strings.Split(keyPath, ".")
	out := make(map[string]any, len(items))
	for _, it := range items {
		out[keyString(pathGet(it, ksegs))] = pathGet(it, vsegs)
	}
	return out
}

// Select returns, for each item, a map holding only the listed keys that
// the item has.
func Select(items []any, keys ...string) []any {
	out := make([]any, len(items))
	for i, it := range items {
		row := make(map[string]any, len(keys))
		for _, k := range keys {
			if v, ok := lookup(it, k); ok {
				row[k] = v
			}
		}
		out[i] = row
	}
	return out
}

// KeyBy indexes items by the string form of the value at keyPath.
func KeyBy(items []any, keyPath string) map[string]any {
	out := make(map[string]any, len(items))
	for _, it := range items {
		k, _ := Get(it, keyPath)
		out[keyString(k)] = it
	}
	return out
}

// PrependKeysWith returns a copy of m with prefix added to every top-level
// key.
func PrependKeysWith(m map[string]any, prefix string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[prefix+k] = v
	}
	return out
}
