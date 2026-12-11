package testing

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// JSON asserts against one level of a JSON document, fluently: the source
// framework's AssertableJson. Methods return the receiver so calls chain:
//
//	gtest.AssertJSONFluent(t, body, func(j *gtest.JSON) {
//		j.Where("data.title", "Hi").Has("data.id").Has("meta", func(m *gtest.JSON) { m.Etc() })
//	})
//
// A scope (the whole document, or a nested one opened by Has with a
// callback, First or Each) fails when the test did not interact with every
// one of its properties, unless Etc was called. Failures are reported with
// t.Errorf and the chain carries on.
type JSON struct {
	t          TB
	props      any
	path       string
	interacted []string
}

// NewJSON makes a JSON assertion scope over data, any Go value that encodes
// to a JSON object or array (the source's AssertableJson::fromArray). The
// root scope is not checked for unexpected properties unless Interacted is
// called.
func NewJSON(t TB, data any) *JSON {
	t.Helper()
	v, err := normalize(data)
	if err != nil {
		t.Errorf("cannot encode the JSON data: %v", err)
	}
	if !isArray(v) {
		t.Errorf("The JSON data must be an object or an array.")
		v = newObject()
	}
	return &JSON{t: t, props: v}
}

// AssertJSONFluent decodes body and runs fn on its root scope. When the root
// is an object, every top-level property must have been interacted with (or
// Etc called).
func AssertJSONFluent(t TB, body []byte, fn func(j *JSON)) {
	t.Helper()
	js := NewJSONString(body)
	if !js.valid(t) {
		return
	}
	if !isArray(js.decoded) {
		t.Errorf("The response JSON is not an object or an array.")
		return
	}
	j := &JSON{t: t, props: js.decoded}
	fn(j)
	if isAssoc(js.decoded) {
		j.Interacted()
	}
}

// isAssoc is Arr::isAssoc: an array whose keys are not 0..n-1.
func isAssoc(v any) bool {
	o, ok := v.(*object)
	return ok && !o.isList()
}

func (j *JSON) dotPath(key string) string {
	if j.path == "" {
		return key
	}
	return strings.TrimRight(j.path+"."+key, ".")
}

func (j *JSON) prop(key string) any {
	v, _ := arrGet(j.props, key)
	return v
}

func (j *JSON) interactsWith(key string) {
	p, _, _ := strings.Cut(key, ".")
	if !slices.Contains(j.interacted, p) {
		j.interacted = append(j.interacted, p)
	}
}

// Interacted fails when the scope has properties the test did not interact
// with. It runs automatically for nested scopes and for an object root.
func (j *JSON) Interacted() {
	j.t.Helper()
	for _, k := range arrayKeys(j.props) {
		if !slices.Contains(j.interacted, k) {
			if j.path != "" {
				j.t.Errorf("Unexpected properties were found in scope [%s].", j.path)
			} else {
				j.t.Errorf("Unexpected properties were found on the root level.")
			}
			return
		}
	}
}

// Etc marks every property of the scope as interacted with, allowing
// properties the test does not assert on.
func (j *JSON) Etc() *JSON {
	j.interacted = arrayKeys(j.props)
	return j
}

// Value returns the scope's data as plain Go values (map[string]any or
// []any; the source's toArray).
func (j *JSON) Value() any { return plain(j.props) }

// ToMap returns the scope's data as a map; a list is keyed "0", "1", ….
func (j *JSON) ToMap() map[string]any {
	keys, vals := entries(j.props)
	m := make(map[string]any, len(keys))
	for _, k := range keys {
		m[k] = plain(vals[k])
	}
	return m
}

// Dump writes the scope's data, or the property at key, to standard error
// as indented JSON.
func (j *JSON) Dump(key ...string) *JSON {
	k := ""
	if len(key) > 0 {
		k = key[0]
	}
	_, _ = fmt.Fprintln(os.Stderr, encode(j.prop(k), true, false))
	return j
}

func (j *JSON) assertCount(v any, n int, msg string) bool {
	j.t.Helper()
	c, ok := countOf(v)
	if !ok || c != n {
		j.t.Errorf("%s", msg)
		return false
	}
	return true
}

// Count asserts that the scope has n elements.
func (j *JSON) Count(n int) *JSON {
	j.t.Helper()
	msg := "Root level does not have the expected size."
	if p := j.dotPath(""); p != "" {
		msg = fmt.Sprintf("Property [%s] does not have the expected size.", p)
	}
	j.assertCount(j.props, n, msg)
	return j
}

// CountOf asserts that the property at key has n elements (the source's
// count($key, $length)).
func (j *JSON) CountOf(key string, n int) *JSON {
	j.t.Helper()
	j.assertCount(j.prop(key), n, fmt.Sprintf("Property [%s] does not have the expected size.", j.dotPath(key)))
	return j
}

// CountBetween asserts that the scope has between lo and hi elements,
// inclusive.
func (j *JSON) CountBetween(lo, hi int) *JSON {
	j.t.Helper()
	n, _ := countOf(j.props)
	p := j.dotPath("")
	if n < lo {
		if p != "" {
			j.t.Errorf("Property [%s] size is not greater than or equal to [%d].", p, lo)
		} else {
			j.t.Errorf("Root level size is not greater than or equal to [%d].", lo)
		}
		return j
	}
	if n > hi {
		if p != "" {
			j.t.Errorf("Property [%s] size is not less than or equal to [%d].", p, hi)
		} else {
			j.t.Errorf("Root level size is not less than or equal to [%d].", hi)
		}
	}
	return j
}

func (j *JSON) has(key string) bool {
	j.t.Helper()
	if !arrHas(j.props, key) {
		j.t.Errorf("Property [%s] does not exist.", j.dotPath(key))
		return false
	}
	j.interactsWith(key)
	return true
}

// Has asserts that the property at key (a dot path) exists. The optional
// arguments follow the source's has($key, $length, $callback):
//
//	Has("tags", 3)                    // and has 3 elements
//	Has("author", func(a *JSON) {…}) // and scope into it
//	Has("posts", 2, func(p *JSON) {…}) // has 2 elements; scope into the first
//	Has("posts", nil, func(p *JSON) {…}) // scope into the first element
func (j *JSON) Has(key string, args ...any) *JSON {
	j.t.Helper()
	var (
		count    *int
		callback func(*JSON)
	)
	switch len(args) {
	case 0:
	case 1:
		switch a := args[0].(type) {
		case int:
			count = &a
		case func(*JSON):
			callback = a
		case nil:
		default:
			j.t.Errorf("Has: unsupported argument of type %T.", a)
			return j
		}
	case 2:
		switch a := args[0].(type) {
		case int:
			count = &a
		case nil:
		default:
			j.t.Errorf("Has: unsupported argument of type %T.", a)
			return j
		}
		fn, ok := args[1].(func(*JSON))
		if !ok {
			j.t.Errorf("Has: unsupported argument of type %T.", args[1])
			return j
		}
		if !j.has(key) {
			return j
		}
		return j.scope(key, func(s *JSON) {
			s.t.Helper()
			if count != nil && !s.assertCount(s.props, *count, countMessage(s.dotPath(""))) {
				return
			}
			s.First(fn).Etc()
		})
	default:
		j.t.Errorf("Has: too many arguments.")
		return j
	}
	if !j.has(key) {
		return j
	}
	if callback != nil {
		return j.scope(key, callback)
	}
	if count != nil {
		return j.CountOf(key, *count)
	}
	return j
}

func countMessage(path string) string {
	if path == "" {
		return "Root level does not have the expected size."
	}
	return fmt.Sprintf("Property [%s] does not have the expected size.", path)
}

// HasAll asserts that every key exists.
func (j *JSON) HasAll(keys ...string) *JSON {
	j.t.Helper()
	for _, k := range keys {
		j.Has(k)
	}
	return j
}

// HasAllCounts asserts that every key exists with the given number of
// elements (the source's hasAll(['key' => count])). Keys are checked in
// sorted order.
func (j *JSON) HasAllCounts(counts map[string]int) *JSON {
	j.t.Helper()
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range counts {
			if !yield(k) {
				return
			}
		}
	}) {
		j.Has(k, counts[k])
	}
	return j
}

// HasAny asserts that at least one of keys exists.
func (j *JSON) HasAny(keys ...string) *JSON {
	j.t.Helper()
	found := false
	for _, k := range keys {
		if arrHas(j.props, k) {
			found = true
			break
		}
	}
	if !found {
		j.t.Errorf("None of properties [%s] exist.", strings.Join(keys, ", "))
	}
	for _, k := range keys {
		j.interactsWith(k)
	}
	return j
}

// Missing asserts that the property at key does not exist.
func (j *JSON) Missing(key string) *JSON {
	j.t.Helper()
	if arrHas(j.props, key) {
		j.t.Errorf("Property [%s] was found while it was expected to be missing.", j.dotPath(key))
	}
	return j
}

// MissingAll asserts that none of keys exists.
func (j *JSON) MissingAll(keys ...string) *JSON {
	j.t.Helper()
	for _, k := range keys {
		j.Missing(k)
	}
	return j
}

// Where asserts that the property at key equals expected (object key order
// is ignored; types must match), or, when expected is a func(any) bool, that
// the func accepts its value.
func (j *JSON) Where(key string, expected any) *JSON {
	j.t.Helper()
	if !j.has(key) {
		return j
	}
	actual := j.prop(key)
	if fn, ok := expected.(func(any) bool); ok {
		if !fn(plain(actual)) {
			j.t.Errorf("Property [%s] was marked as invalid using a closure.", j.dotPath(key))
		}
		return j
	}
	exp, err := normalize(expected)
	if err != nil {
		j.t.Errorf("cannot encode the expected value as JSON: %v", err)
		return j
	}
	if !strictEqual(exp, actual) {
		j.t.Errorf("Property [%s] does not match the expected value.", j.dotPath(key))
	}
	return j
}

// WhereNot asserts that the property at key exists and does not equal
// expected, or that a func(any) bool expected rejects its value.
func (j *JSON) WhereNot(key string, expected any) *JSON {
	j.t.Helper()
	if !j.has(key) {
		return j
	}
	actual := j.prop(key)
	if fn, ok := expected.(func(any) bool); ok {
		if fn(plain(actual)) {
			j.t.Errorf("Property [%s] was marked as invalid using a closure.", j.dotPath(key))
		}
		return j
	}
	exp, err := normalize(expected)
	if err != nil {
		j.t.Errorf("cannot encode the expected value as JSON: %v", err)
		return j
	}
	if strictEqual(exp, actual) {
		j.t.Errorf("Property [%s] contains a value that should be missing: [%s, %s]", j.dotPath(key), key, phpString(exp))
	}
	return j
}

// WhereNull asserts that the property at key exists and is null.
func (j *JSON) WhereNull(key string) *JSON {
	j.t.Helper()
	if j.has(key) && j.prop(key) != nil {
		j.t.Errorf("Property [%s] should be null.", j.dotPath(key))
	}
	return j
}

// WhereNotNull asserts that the property at key exists and is not null.
func (j *JSON) WhereNotNull(key string) *JSON {
	j.t.Helper()
	if j.has(key) && j.prop(key) == nil {
		j.t.Errorf("Property [%s] should not be null.", j.dotPath(key))
	}
	return j
}

// WhereAll runs Where for every key, in sorted key order.
func (j *JSON) WhereAll(bindings map[string]any) *JSON {
	j.t.Helper()
	for _, k := range slices.Sorted(mapKeys(bindings)) {
		j.Where(k, bindings[k])
	}
	return j
}

// WhereType asserts that the property at key has one of types, the names of
// PHP's gettype: "string", "integer", "double", "boolean", "array" or
// "null". A type may be a union written "string|null".
func (j *JSON) WhereType(key string, types ...string) *JSON {
	j.t.Helper()
	if !j.has(key) {
		return j
	}
	var want []string
	for _, t := range types {
		want = append(want, strings.Split(t, "|")...)
	}
	if !slices.Contains(want, gettype(j.prop(key))) {
		j.t.Errorf("Property [%s] is not of expected type [%s].", j.dotPath(key), strings.Join(want, "|"))
	}
	return j
}

// WhereAllType runs WhereType for every key, in sorted key order.
func (j *JSON) WhereAllType(bindings map[string]string) *JSON {
	j.t.Helper()
	keys := make([]string, 0, len(bindings))
	for k := range bindings {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		j.WhereType(k, bindings[k])
	}
	return j
}

// WhereContains asserts that the property at key (or, when it is missing or
// null, the scope itself) contains every expected value. expected is one
// value or a []any of values; a func(any) bool value matches when it accepts
// an element. Elements that are objects also match by their own key
// property, so WhereContains("id", []any{1, 2}) passes on [{"id":1},{"id":2}].
func (j *JSON) WhereContains(key string, expected any) *JSON {
	j.t.Helper()
	actual := j.prop(key)
	if actual == nil {
		actual = j.props
	}
	var items []any
	if isArray(actual) {
		keys, vals := entries(actual)
		for _, k := range keys {
			items = append(items, vals[k])
		}
	} else {
		items = []any{actual}
	}

	searches, err := containsSearches(expected)
	if err != nil {
		j.t.Errorf("cannot encode the expected value as JSON: %v", err)
		return j
	}
	var missing []any
	hasFunc := false
	for _, s := range searches {
		if fn, ok := s.(func(any) bool); ok {
			if !slices.ContainsFunc(items, func(item any) bool { return fn(plain(item)) }) {
				missing = append(missing, s)
				hasFunc = true
			}
			continue
		}
		found := slices.ContainsFunc(items, func(item any) bool {
			v, _ := dataGet(item, key)
			if !isArray(item) {
				v = nil
			}
			return strictEqual(s, v) || strictEqual(s, item)
		})
		if !found {
			missing = append(missing, s)
		}
	}
	if len(missing) == 0 {
		return j
	}
	if hasFunc {
		j.t.Errorf("Property [%s] does not contain a value that passes the truth test within the given closure.", key)
		return j
	}
	parts := make([]string, len(missing))
	for i, m := range missing {
		parts[i] = phpString(m)
	}
	j.t.Errorf("Property [%s] does not contain [%s].", key, strings.Join(parts, ", "))
	return j
}

func containsSearches(expected any) ([]any, error) {
	switch e := expected.(type) {
	case nil:
		return nil, nil
	case func(any) bool:
		return []any{e}, nil
	case []any:
		out := make([]any, len(e))
		for i, v := range e {
			if fn, ok := v.(func(any) bool); ok {
				out[i] = fn
				continue
			}
			n, err := normalize(v)
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	}
	n, err := normalize(expected)
	if err != nil {
		return nil, err
	}
	if list, ok := n.([]any); ok {
		return list, nil
	}
	return []any{n}, nil
}

func (j *JSON) scope(key string, fn func(*JSON)) *JSON {
	j.t.Helper()
	props := j.prop(key)
	path := j.dotPath(key)
	if !isArray(props) {
		j.t.Errorf("Property [%s] is not scopeable.", path)
		return j
	}
	s := &JSON{t: j.t, props: props, path: path}
	fn(s)
	s.Interacted()
	return j
}

// First scopes into the first element of the scope.
func (j *JSON) First(fn func(*JSON)) *JSON {
	j.t.Helper()
	keys := arrayKeys(j.props)
	if len(keys) == 0 {
		if p := j.dotPath(""); p != "" {
			j.t.Errorf("Cannot scope directly onto the first element of property [%s] because it is empty.", p)
		} else {
			j.t.Errorf("Cannot scope directly onto the first element of the root level because it is empty.")
		}
		return j
	}
	j.interactsWith(keys[0])
	return j.scope(keys[0], fn)
}

// Each scopes into every element of the scope in turn.
func (j *JSON) Each(fn func(*JSON)) *JSON {
	j.t.Helper()
	keys := arrayKeys(j.props)
	if len(keys) == 0 {
		if p := j.dotPath(""); p != "" {
			j.t.Errorf("Cannot scope directly onto each element of property [%s] because it is empty.", p)
		} else {
			j.t.Errorf("Cannot scope directly onto each element of the root level because it is empty.")
		}
		return j
	}
	for _, k := range keys {
		j.interactsWith(k)
		j.scope(k, fn)
	}
	return j
}
