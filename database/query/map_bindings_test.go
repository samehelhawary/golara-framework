package query

import (
	"reflect"
	"testing"
)

// MapBindings converts the values bound after it, including those merged
// from nested wheres, subqueries and MergeWheres; clones keep it and new
// queries do not.
func TestMapBindings(t *testing.T) {
	double := func(v any) any {
		if n, ok := v.(int); ok {
			return n * 2
		}
		return v
	}
	sub := base().From("p").Where("x", 5)
	b := base().From("t").MapBindings(double).
		Where("a", 1).
		Where(func(q *Builder) { q.Where("b", 2) }).
		WhereIn("c", []any{3, "s"}).
		WhereIn("d", sub).
		MergeWheres(nil, []any{4})
	want := []any{2, 4, 6, "s", 10, 8}
	if got := b.Bindings(); !reflect.DeepEqual(got, want) {
		t.Fatalf("bindings %v, want %v", got, want)
	}
	if got := sub.Bindings(); !reflect.DeepEqual(got, []any{5}) {
		t.Fatalf("the subquery is unchanged: %v", got)
	}
	if got := b.Clone().Where("e", 7).Bindings(); got[len(got)-1] != 14 {
		t.Fatalf("clone: %v", got)
	}
	if got := b.NewQuery().Where("e", 7).Bindings(); got[0] != 7 {
		t.Fatalf("new query: %v", got)
	}
	if got := base().From("t").Where("a", 1).Bindings(); got[0] != 1 {
		t.Fatalf("without a map: %v", got)
	}
}
