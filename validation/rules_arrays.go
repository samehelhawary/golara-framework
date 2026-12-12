package validation

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/support/str"
)

func init() {
	registerRule(ruleDef{Name: "array", Fn: ruleArray, MaxArgs: -1})
	registerRule(ruleDef{Name: "array_keys", Fn: ruleArray, MinArgs: 1, MaxArgs: -1})
	registerRule(ruleDef{Name: "list", Fn: ruleList})
	registerRule(ruleDef{Name: "distinct", Fn: ruleDistinct, MaxArgs: 2})
	registerRule(ruleDef{Name: "in", Fn: ruleIn, MaxArgs: -1})
	registerRule(ruleDef{Name: "not_in", Fn: ruleNotIn, MaxArgs: -1})
	registerRule(ruleDef{Name: "in_array", Fn: ruleInArray, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "in_array_keys", Fn: ruleInArrayKeys, MaxArgs: -1})
	registerRule(ruleDef{Name: "contains", Fn: ruleContains, MaxArgs: -1})
	registerRule(ruleDef{Name: "doesnt_contain", Fn: ruleDoesntContain, MaxArgs: -1})
	registerRule(ruleDef{Name: "confirmed", Fn: ruleConfirmed, Dependent: true, MaxArgs: 1})
	registerRule(ruleDef{Name: "same", Fn: ruleSame, Dependent: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "different", Fn: ruleDifferent, Dependent: true, MinArgs: 1, MaxArgs: -1})
}

// Source: ValidatesAttributes::validateArray and validateArrayKeys
func ruleArray(v *Value, p *Params) bool {
	if !isArray(v.Value) {
		return false
	}
	if len(p.Args) == 0 {
		return true
	}
	for _, k := range arrayKeys(v.Value) {
		if !slices.Contains(p.Args, k) {
			return false
		}
	}
	return true
}

// Source: ValidatesAttributes::validateList (array_is_list)
func ruleList(v *Value, _ *Params) bool {
	switch t := v.Value.(type) {
	case []any, []string:
		return true
	case map[string]any:
		for i := range len(t) {
			if _, ok := t[strconv.Itoa(i)]; !ok {
				return false
			}
		}
		return true
	}
	return false
}

// Source: ValidatesAttributes::validateIn
func ruleIn(v *Value, p *Params) bool {
	if isArray(v.Value) && v.HasRule("array") {
		for _, e := range arrayValues(v.Value) {
			if isArray(e) {
				return false
			}
			if !slices.Contains(p.Args, phpString(e)) {
				return false
			}
		}
		return true
	}
	if isArray(v.Value) {
		return false
	}
	return slices.Contains(p.Args, phpString(v.Value))
}

// Source: ValidatesAttributes::validateNotIn
func ruleNotIn(v *Value, p *Params) bool {
	values := []any{v.Value}
	if isArray(v.Value) {
		values = arrayValues(v.Value)
	}
	for _, e := range values {
		if matchesAnyParameter(e, p.Args) {
			return false
		}
	}
	return true
}

// Source: ValidatesAttributes::valueMatchesAnyParameter
func matchesAnyParameter(value any, params []string) bool {
	if isArray(value) {
		return false
	}
	s := phpString(value)
	for _, param := range params {
		if s == param || (isNumericString(s) && isNumericString(param) && numbersEqual(s, param)) {
			return true
		}
	}
	return false
}

// leadingExplicitPath is ValidationData::getLeadingExplicitAttributePath:
// the part of a pattern before its first wildcard.
func leadingExplicitPath(pattern string) string {
	before, _, _ := strings.Cut(pattern, "*")
	return strings.TrimRight(before, ".")
}

// flattenFrom returns the leaves of data under path, keyed by their full
// dotted keys, as Arr::dot(extractDataFromPath(...)) does. Empty arrays are
// leaves.
func flattenFrom(data map[string]any, path string) map[string]any {
	out := map[string]any{}
	var root any = data
	prefix := ""
	if path != "" {
		v, ok := Get(data, path)
		if !ok {
			return out
		}
		root, prefix = v, path
	}
	var walk func(key string, v any)
	walk = func(key string, v any) {
		if isArray(v) && arrayLen(v) > 0 {
			keys, values := arrayKeys(v), arrayValues(v)
			for i, k := range keys {
				if key == "" {
					walk(k, values[i])
				} else {
					walk(key+"."+k, values[i])
				}
			}
			return
		}
		if key != "" {
			out[key] = v
		}
	}
	walk(prefix, root)
	return out
}

// Source: ValidatesAttributes::validateDistinct
func ruleDistinct(v *Value, p *Params) bool {
	mode := distinctLoose
	if slices.Contains(p.Args, "strict") {
		mode = distinctStrict
	}
	if s, ok := v.Value.(string); ok && slices.Contains(p.Args, "ignore_case") && utf8.ValidString(s) {
		mode = distinctFold
	}
	pattern := patternOf(v)
	idx := distinctIndexFor(v, pattern, mode)
	key, misc := distinctKey(v.Value, mode)
	if misc {
		// Values that loose comparison matches across types (null, bools,
		// arrays, NAN) are compared with every sibling.
		for i := range idx.entries {
			if e := &idx.entries[i]; e.attr != v.Attribute && distinctEqual(e.val, v.Value, mode) {
				return false
			}
		}
		return true
	}
	for _, i := range idx.buckets[key] {
		if e := &idx.entries[i]; e.attr != v.Attribute && distinctEqual(e.val, v.Value, mode) {
			return false
		}
	}
	for _, i := range idx.misc {
		if e := &idx.entries[i]; e.attr != v.Attribute && distinctEqual(e.val, v.Value, mode) {
			return false
		}
	}
	return true
}

type distinctMode uint8

const (
	distinctLoose distinctMode = iota
	distinctStrict
	distinctFold
)

// distinctIndex groups the values under a pattern by a key that equal
// values always share, so each check compares a handful of candidates
// instead of every sibling.
type distinctIndex struct {
	entries []distinctEntry
	buckets map[string][]int
	misc    []int
}

type distinctEntry struct {
	attr string
	val  any
}

func distinctIndexFor(v *Value, pattern string, mode distinctMode) *distinctIndex {
	r, cached := v.scope.(*Result)
	cacheKey := string(rune('0'+mode)) + pattern
	if cached {
		if idx, ok := r.distinct[cacheKey]; ok {
			return idx
		}
	}
	idx := &distinctIndex{buckets: map[string][]int{}}
	re := wildcardMatcher(pattern)
	for key, other := range flattenFrom(v.Data(), leadingExplicitPath(pattern)) {
		if !re(key) {
			continue
		}
		i := len(idx.entries)
		idx.entries = append(idx.entries, distinctEntry{attr: key, val: other})
		if k, misc := distinctKey(other, mode); misc {
			idx.misc = append(idx.misc, i)
		} else {
			idx.buckets[k] = append(idx.buckets[k], i)
		}
	}
	if cached {
		if r.distinct == nil {
			r.distinct = map[string]*distinctIndex{}
		}
		r.distinct[cacheKey] = idx
	}
	return idx
}

// distinctKey returns the bucket key of v, or misc when v may equal values
// of other buckets.
func distinctKey(v any, mode distinctMode) (key string, misc bool) {
	if v == nil || isArray(v) {
		return "", true
	}
	if _, ok := v.(bool); ok {
		if mode == distinctStrict {
			return "b:" + phpString(v), false
		}
		return "", true
	}
	if mode == distinctFold {
		if !isScalar(v) {
			return "", true
		}
		return "f:" + foldKey(phpString(v)), false
	}
	if s, ok := v.(string); ok {
		if isNumericString(s) {
			if mode == distinctStrict {
				return "s:" + s, false
			}
			n, _ := parsePHPNum(s)
			return numKey(n)
		}
		switch s {
		case "INF", "-INF", "NAN":
			return "", true // equal to the float's string form
		}
		return "s:" + s, false
	}
	if n, ok := goNum(v); ok {
		k, misc := numKey(n)
		if mode == distinctStrict && !misc {
			return phpType(v) + k, false
		}
		return k, misc
	}
	return "", true
}

func numKey(n phpNum) (string, bool) {
	f := n.float()
	if math.IsNaN(f) {
		return "", true
	}
	if f == 0 {
		return "n:0", false
	}
	return "n:" + strconv.FormatFloat(f, 'g', -1, 64), false
}

// foldKey maps s to a representative of its case-folding class, so strings
// equal under strings.EqualFold share it.
func foldKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		m := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < m {
				m = f
			}
		}
		b.WriteRune(m)
	}
	return b.String()
}

func distinctEqual(other, value any, mode distinctMode) bool {
	switch mode {
	case distinctFold:
		o := phpString(other)
		return isScalar(other) && utf8.ValidString(o) && strings.EqualFold(o, phpString(value))
	case distinctStrict:
		return strictEqual(other, value)
	}
	return looseEqual(other, value)
}

// patternOf returns the rule key v came from ("foo.*.id" for "foo.1.id").
func patternOf(v *Value) string {
	if v.Pattern != "" {
		return v.Pattern
	}
	return v.Attribute
}

// wildcardMatcher matches dotted keys against a pattern whose "*" stands
// for one key segment.
func wildcardMatcher(pattern string) func(string) bool {
	parts := strings.Split(pattern, ".")
	return func(key string) bool {
		segs := strings.Split(key, ".")
		if len(segs) != len(parts) {
			return false
		}
		for i, p := range parts {
			if p != "*" && p != segs[i] {
				if !strings.Contains(p, "*") || !str.Is(p, segs[i]) {
					return false
				}
			}
		}
		return true
	}
}

// Source: ValidatesAttributes::validateInArray
func ruleInArray(v *Value, p *Params) bool {
	pattern := p.Args[0]
	for key, other := range flattenFrom(v.Data(), leadingExplicitPath(pattern)) {
		if str.Is(pattern, key) && strictEqual(other, v.Value) {
			return true
		}
	}
	return false
}

// Source: ValidatesAttributes::validateInArrayKeys
func ruleInArrayKeys(v *Value, p *Params) bool {
	if !isArray(v.Value) || len(p.Args) == 0 {
		return false
	}
	keys := arrayKeys(v.Value)
	for _, param := range p.Args {
		if slices.Contains(keys, param) {
			return true
		}
	}
	return false
}

// Source: ValidatesAttributes::validateContains
func ruleContains(v *Value, p *Params) bool {
	if !isArray(v.Value) {
		return false
	}
	values := arrayValues(v.Value)
	for _, param := range p.Args {
		if !slices.ContainsFunc(values, func(e any) bool { return looseEqual(param, e) }) {
			return false
		}
	}
	return true
}

// Source: ValidatesAttributes::validateDoesntContain
func ruleDoesntContain(v *Value, p *Params) bool {
	if !isArray(v.Value) {
		return false
	}
	for _, e := range arrayValues(v.Value) {
		if isArray(e) || (!isScalar(e) && e != nil) {
			continue
		}
		if slices.Contains(p.Args, phpString(e)) {
			return false
		}
	}
	return true
}

// Source: ValidatesAttributes::validateConfirmed
func ruleConfirmed(v *Value, p *Params) bool {
	other := v.Attribute + "_confirmation"
	if len(p.Args) > 0 && p.Args[0] != "" {
		other = p.Args[0]
	}
	val, _ := v.Lookup(other)
	return strictEqual(v.Value, val)
}

// Source: ValidatesAttributes::validateSame
func ruleSame(v *Value, p *Params) bool {
	other, _ := v.Lookup(p.Args[0])
	return strictEqual(v.Value, other)
}

// Source: ValidatesAttributes::validateDifferent
func ruleDifferent(v *Value, p *Params) bool {
	for _, param := range p.Args {
		if other, ok := v.Lookup(param); ok && strictEqual(v.Value, other) {
			return false
		}
	}
	return true
}
