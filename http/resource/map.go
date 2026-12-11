package resource

import (
	"strings"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Map is a resource's output object: its fields in the order written, as
// the source framework's toArray arrays keep theirs.
//
//	resource.Map{
//		{"id", u.ID},
//		{"name", u.Name},
//		{"secret", resource.When(isAdmin, u.Secret)},
//		resource.MergeWhen(isAdmin, resource.Map{{"first_secret", "value"}}),
//	}
//
// An empty Map is written as [], as the source framework writes an empty
// PHP array.
type Map []Field

// Field is one key and value of a Map. Merge, MergeWhen, MergeUnless and
// Attributes return special fields that merge their values into the
// enclosing Map (or list) instead.
type Field [2]any

// MissingValue is the value of a field that is left out of the output
// (the source framework's MissingValue). When and the other conditional
// helpers return Missing when their condition fails.
type MissingValue struct{}

// Missing is the value of a field that is left out of the output.
var Missing = MissingValue{}

// mergeKey marks a Field that merges its value.
type mergeKey struct{}

// isMerge reports whether f is a merge field.
func (f Field) isMerge() bool { _, ok := f[0].(mergeKey); return ok }

// value evaluates a lazily computed value: a func() any is called, as the
// source framework's value() helper calls closures.
func value(v any) any {
	if f, ok := v.(func() any); ok {
		return f()
	}
	return v
}

// apply evaluates a value that receives an argument: a func(any) any is
// called with arg, a func() any without it.
func apply(v, arg any) any {
	switch f := v.(type) {
	case func(any) any:
		return f(arg)
	case func() any:
		return f()
	}
	return v
}

// orMissing returns the evaluated default, or Missing when there is none.
func orMissing(def []any) any {
	if len(def) > 0 {
		return value(def[0])
	}
	return Missing
}

// When returns value when cond is true; otherwise the default, or Missing
// so the field is left out. A func() any value or default is called only
// when it is used.
func When(cond bool, val any, def ...any) any {
	if cond {
		return value(val)
	}
	return orMissing(def)
}

// Unless is When with the condition inverted.
func Unless(cond bool, val any, def ...any) any { return When(!cond, val, def...) }

// WhenNull returns v when it is nil; otherwise the default or Missing. A
// typed nil pointer in v is not nil (Go interface semantics).
func WhenNull(v any, def ...any) any {
	if v == nil {
		return nil
	}
	return orMissing(def)
}

// WhenNotNull returns v when it is not nil; otherwise the default or
// Missing.
func WhenNotNull(v any, def ...any) any {
	if v != nil {
		return v
	}
	return orMissing(def)
}

// Transform returns fn(v) when v is filled (not nil, not a blank string,
// not an empty Map or list), the source framework's transform helper;
// otherwise the default, or Missing.
func Transform(v any, fn func(any) any, def ...any) any {
	if blank(v) {
		return orMissing(def)
	}
	return fn(v)
}

// blank is the source framework's blank(): nil, a whitespace-only string,
// or an empty Map or list. Numbers and booleans are never blank.
func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case Map:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}

// Merge merges the fields of a Map, or the output of a resource, into the
// enclosing Map; in a list, it splices the items of a list or collection.
func Merge(v any) Field { return MergeWhen(true, v) }

// MergeWhen merges v when cond is true, else the default (merged too)
// when one is given, else nothing.
func MergeWhen(cond bool, v any, def ...any) Field {
	if cond {
		return Field{mergeKey{}, value(v)}
	}
	if len(def) > 0 {
		return Field{mergeKey{}, value(def[0])}
	}
	return Field{mergeKey{}, Missing}
}

// MergeUnless is MergeWhen with the condition inverted.
func MergeUnless(cond bool, v any, def ...any) Field { return MergeWhen(!cond, v, def...) }

// Attributes merges the given keys of m's serialized attributes (the
// source framework's attributes()), in m's attribute order.
func Attributes[M any](m *M, keys ...string) Field {
	attrs, err := strata.ToMap(m)
	if err != nil {
		return Field{mergeKey{}, errorValue{err}}
	}
	var out Map
	for k, v := range attrs.All() {
		for _, want := range keys {
			if k == want {
				out = append(out, Field{k, v})
				break
			}
		}
	}
	return Field{mergeKey{}, out}
}

// errorValue carries an error from a helper to the resolution, which
// returns it.
type errorValue struct{ err error }

// WhenLoaded returns value when m's relation is loaded (the source
// framework's whenLoaded); otherwise the default, or Missing. Pass a
// func() any to build the value only when it is used:
//
//	{"posts", resource.WhenLoaded(&u, "posts", func() any { return PostResource.Collection(u.Posts) })}
//
// Unlike the source, the relation's value is not looked up by name, so a
// loaded but empty one-relation still calls value: use WhenLoadedRel to
// get null for it.
func WhenLoaded[M any](m *M, relation string, val any, def ...any) any {
	if !strata.RelationLoaded(m, relation) {
		return orMissing(def)
	}
	return value(val)
}

// WhenLoadedRel is WhenLoaded for a typed relation: a loaded one-relation
// holding no model gives null without calling value, as the source does.
func WhenLoadedRel[P, R any](p P, rel *strata.Relation[P, R], val any, def ...any) any {
	if rel == nil || !strata.RelLoaded(rel, p) {
		return orMissing(def)
	}
	if rel.One != nil && isNilValue(*rel.One(p)) {
		return nil
	}
	return value(val)
}

// WhenCounted returns m's "<relation>_count" aggregate (WithCount,
// LoadCount) when it was loaded; otherwise the default, or Missing. A nil
// value returns the count; a func(any) any receives it. A null count is
// null.
func WhenCounted[M any](m *M, relation string, val any, def ...any) any {
	return whenAggregate(m, str.Finish(str.Snake(relation), "_count"), val, def)
}

// WhenAggregated returns m's "<relation>_<fn>_<column>" aggregate
// (WithSum, WithAvg...) like WhenCounted.
func WhenAggregated[M any](m *M, relation, column, fn string, val any, def ...any) any {
	name := str.Finish(str.Snake(relation)+"_"+fn+"_", column)
	return whenAggregate(m, name, val, def)
}

// WhenExistsLoaded returns m's "<relation>_exists" aggregate (WithExists)
// as a boolean, like WhenCounted.
func WhenExistsLoaded[M any](m *M, relation string, val any, def ...any) any {
	name := str.Finish(str.Snake(relation), "_exists")
	if _, ok := strata.Aggregate(m, name); !ok {
		return orMissing(def)
	}
	// The source casts the exists column to a boolean; drivers return 0/1.
	exists, _ := strata.AggregateBool(m, name)
	if val == nil {
		return exists
	}
	return apply(val, exists)
}

func whenAggregate[M any](m *M, name string, val any, def []any) any {
	v, ok := strata.Aggregate(m, name)
	if !ok {
		return orMissing(def)
	}
	if val == nil || v == nil {
		return v
	}
	return apply(val, v)
}

// WhenPivotLoaded returns value when m was loaded through a
// belongsToMany relation and carries its pivot row (the source
// framework's whenPivotLoaded); otherwise the default, or Missing. A
// func(map[string]any) any value receives the pivot row. The source also
// checks the pivot table's name, which loaded models do not record.
func WhenPivotLoaded[M any](m *M, val any, def ...any) any {
	pivot := strata.PivotOf(m)
	if pivot == nil {
		return orMissing(def)
	}
	if f, ok := val.(func(map[string]any) any); ok {
		return f(pivot)
	}
	return value(val)
}
