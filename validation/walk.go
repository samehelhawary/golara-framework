package validation

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// expanded is one concrete attribute a wildcard pattern expands to, with the
// values its asterisks took.
type expanded struct {
	key     string
	indices []string
}

// expand returns the concrete attributes a wildcard pattern matches in data,
// by walking the data tree. It gives the same attributes as the source
// framework's ValidationData::initializeAndGatherData:
//
//   - an asterisk iterates the children of a map or list (map keys in sorted
//     order, as Go maps have no order) and matches nothing on scalars,
//     missing values and empty containers;
//   - an explicit segment below an existing match is produced even when it
//     is missing, so "items.*.name" yields "items.0.name" for items[0]
//     without a name, and a "required" rule fails on it; a scalar in the way
//     counts as missing.
func expand(pattern string, data map[string]any) []expanded {
	segs := strings.Split(pattern, ".")
	var out []expanded
	walk(data, true, segs, 0, "", nil, &out)
	return out
}

func walk(node any, exists bool, segs []string, i int, prefix string, idx []string, out *[]expanded) {
	if i == len(segs) {
		*out = append(*out, expanded{key: prefix, indices: idx})
		return
	}
	seg := segs[i]
	join := func(k string) string {
		if prefix == "" {
			return k
		}
		return prefix + "." + k
	}
	if seg == "*" {
		if !exists {
			return
		}
		switch t := node.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(t)) {
				walk(t[k], true, segs, i+1, join(k), appendIdx(idx, k), out)
			}
		case []any:
			for n, child := range t {
				k := strconv.Itoa(n)
				walk(child, true, segs, i+1, join(k), appendIdx(idx, k), out)
			}
		}
		return
	}
	var child any
	found := false
	if exists {
		switch t := node.(type) {
		case map[string]any:
			child, found = t[seg]
		case []any:
			if n, ok := index(seg, len(t)); ok {
				child, found = t[n], true
			}
		}
	}
	// Below the first wildcard a missing explicit segment is still produced;
	// above it (the leading explicit path) a missing parent stops the walk
	// at the next asterisk, which finds nothing to iterate.
	walk(child, found, segs, i+1, join(seg), idx, out)
}

func appendIdx(idx []string, k string) []string {
	out := make([]string, len(idx), len(idx)+1)
	copy(out, idx)
	return append(out, k)
}

// replaceAsterisks replaces each "*" in key with the next index, the source
// framework's replaceAsterisksInParameters.
func replaceAsterisks(key string, indices []string) string {
	if len(indices) == 0 || !strings.Contains(key, "*") {
		return key
	}
	var b strings.Builder
	n := 0
	for i := 0; i < len(key); i++ {
		if key[i] == '*' && n < len(indices) {
			b.WriteString(indices[n])
			n++
			continue
		}
		b.WriteByte(key[i])
	}
	return b.String()
}
