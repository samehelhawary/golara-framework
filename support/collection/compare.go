package collection

import (
	"cmp"
	"slices"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// Number is the constraint for Sum, Avg and Median.
type Number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
		~float32 | ~float64
}

// Contains reports whether the collection holds v.
func Contains[T comparable](c Collection[T], v T) bool { return slices.Contains(c.items, v) }

// DoesntContain reports whether the collection does not hold v.
func DoesntContain[T comparable](c Collection[T], v T) bool { return !Contains(c, v) }

// Search returns the index of the first item equal to v.
func Search[T comparable](c Collection[T], v T) (int, bool) {
	i := slices.Index(c.items, v)
	return i, i >= 0
}

// After returns the item after the first item equal to v.
func After[T comparable](c Collection[T], v T) (T, bool) {
	return c.AfterFunc(func(x T) bool { return x == v })
}

// Before returns the item before the first item equal to v.
func Before[T comparable](c Collection[T], v T) (T, bool) {
	return c.BeforeFunc(func(x T) bool { return x == v })
}

// Unique returns the items without repeats, keeping first occurrences.
func Unique[T comparable](c Collection[T]) Collection[T] {
	return UniqueBy(c, func(v T) T { return v })
}

// UniqueBy returns the items whose key has not been seen before.
func UniqueBy[T any, K comparable](c Collection[T], key func(T) K) Collection[T] {
	seen := make(map[K]struct{}, len(c.items))
	out := make([]T, 0, len(c.items))
	for _, v := range c.items {
		k := key(v)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, v)
	}
	return Collection[T]{items: slices.Clip(out)}
}

// Duplicates returns the items that repeat an earlier item, in order.
func Duplicates[T comparable](c Collection[T]) Collection[T] {
	return DuplicatesBy(c, func(v T) T { return v })
}

// DuplicatesBy returns the items whose key repeats an earlier item's key.
func DuplicatesBy[T any, K comparable](c Collection[T], key func(T) K) Collection[T] {
	seen := make(map[K]struct{}, len(c.items))
	var out []T
	for _, v := range c.items {
		k := key(v)
		if _, ok := seen[k]; ok {
			out = append(out, v)
			continue
		}
		seen[k] = struct{}{}
	}
	return Collection[T]{items: out}
}

func setOf[T comparable](lists [][]T) map[T]struct{} {
	n := 0
	for _, l := range lists {
		n += len(l)
	}
	set := make(map[T]struct{}, n)
	for _, l := range lists {
		for _, v := range l {
			set[v] = struct{}{}
		}
	}
	return set
}

// Diff returns the items not present in any of the lists.
func Diff[T comparable](c Collection[T], lists ...[]T) Collection[T] {
	set := setOf(lists)
	return c.Filter(func(v T) bool { _, ok := set[v]; return !ok })
}

// Intersect returns the items present in other.
func Intersect[T comparable](c Collection[T], other []T) Collection[T] {
	set := setOf([][]T{other})
	return c.Filter(func(v T) bool { _, ok := set[v]; return ok })
}

// DiffFunc returns the items for which eq matches no item of other, the
// counterpart of the source framework's diffUsing.
func (c Collection[T]) DiffFunc(other []T, eq func(a, b T) bool) Collection[T] {
	return c.Filter(func(v T) bool {
		return !slices.ContainsFunc(other, func(o T) bool { return eq(v, o) })
	})
}

// IntersectFunc returns the items for which eq matches an item of other.
func (c Collection[T]) IntersectFunc(other []T, eq func(a, b T) bool) Collection[T] {
	return c.Filter(func(v T) bool {
		return slices.ContainsFunc(other, func(o T) bool { return eq(v, o) })
	})
}

// Flip maps each item to its index. A repeated item keeps its first
// position and its last index.
func Flip[T comparable](c Collection[T]) *omap.Map[T, int] {
	m := omap.New[T, int](len(c.items))
	for i, v := range c.items {
		m.Set(v, i)
	}
	return m
}

// WhereIn returns the items whose key is one of values.
func WhereIn[T any, K comparable](c Collection[T], key func(T) K, values ...K) Collection[T] {
	set := setOf([][]K{values})
	return c.Filter(func(v T) bool { _, ok := set[key(v)]; return ok })
}

// WhereNotIn returns the items whose key is none of values.
func WhereNotIn[T any, K comparable](c Collection[T], key func(T) K, values ...K) Collection[T] {
	set := setOf([][]K{values})
	return c.Filter(func(v T) bool { _, ok := set[key(v)]; return !ok })
}

// WhereBetween returns the items whose key is within [lo, hi].
func WhereBetween[T any, K cmp.Ordered](c Collection[T], key func(T) K, lo, hi K) Collection[T] {
	return c.Filter(func(v T) bool { k := key(v); return k >= lo && k <= hi })
}

// WhereNotBetween returns the items whose key is outside [lo, hi].
func WhereNotBetween[T any, K cmp.Ordered](c Collection[T], key func(T) K, lo, hi K) Collection[T] {
	return c.Filter(func(v T) bool { k := key(v); return k < lo || k > hi })
}

// Sort returns the items in ascending order.
func Sort[T cmp.Ordered](c Collection[T]) Collection[T] {
	out := slices.Clone(c.items)
	slices.Sort(out)
	return Collection[T]{items: out}
}

// SortDesc returns the items in descending order.
func SortDesc[T cmp.Ordered](c Collection[T]) Collection[T] {
	out := slices.Clone(c.items)
	slices.SortFunc(out, func(a, b T) int { return cmp.Compare(b, a) })
	return Collection[T]{items: out}
}

type keyed[T any, K any] struct {
	key  K
	idx  int
	item T
}

// SortBy returns the items sorted by the key fn returns. Each key is computed
// once. The sort is stable.
func SortBy[T any, K cmp.Ordered](c Collection[T], key func(T) K) Collection[T] {
	return sortByKey(c, key, false)
}

// SortByDesc returns the items sorted by key in descending order.
func SortByDesc[T any, K cmp.Ordered](c Collection[T], key func(T) K) Collection[T] {
	return sortByKey(c, key, true)
}

func sortByKey[T any, K cmp.Ordered](c Collection[T], key func(T) K, desc bool) Collection[T] {
	tmp := make([]keyed[T, K], len(c.items))
	for i, v := range c.items {
		tmp[i] = keyed[T, K]{key(v), i, v}
	}
	// Ties are broken by original position, so the result is stable (as in
	// the source) while using the faster unstable pdqsort.
	if desc {
		slices.SortFunc(tmp, func(a, b keyed[T, K]) int { return cmp.Or(cmp.Compare(b.key, a.key), a.idx-b.idx) })
	} else {
		slices.SortFunc(tmp, func(a, b keyed[T, K]) int { return cmp.Or(cmp.Compare(a.key, b.key), a.idx-b.idx) })
	}
	out := make([]T, len(tmp))
	for i := range tmp {
		out[i] = tmp[i].item
	}
	return Collection[T]{items: out}
}

// Min returns the smallest item.
func Min[T cmp.Ordered](c Collection[T]) (T, bool) {
	if len(c.items) == 0 {
		var zero T
		return zero, false
	}
	return slices.Min(c.items), true
}

// Max returns the largest item.
func Max[T cmp.Ordered](c Collection[T]) (T, bool) {
	if len(c.items) == 0 {
		var zero T
		return zero, false
	}
	return slices.Max(c.items), true
}

// MinBy returns the smallest key fn returns.
func MinBy[T any, K cmp.Ordered](c Collection[T], key func(T) K) (K, bool) {
	return Min(Map(c, key))
}

// MaxBy returns the largest key fn returns.
func MaxBy[T any, K cmp.Ordered](c Collection[T], key func(T) K) (K, bool) {
	return Max(Map(c, key))
}

// Sum returns the sum of the items, or 0 for an empty collection.
func Sum[T Number](c Collection[T]) T {
	var s T
	for _, v := range c.items {
		s += v
	}
	return s
}

// SumBy returns the sum of the values fn returns.
func SumBy[T any, N Number](c Collection[T], fn func(T) N) N {
	var s N
	for _, v := range c.items {
		s += fn(v)
	}
	return s
}

// Avg returns the mean of the items. It returns false for an empty
// collection.
func Avg[T Number](c Collection[T]) (float64, bool) {
	if len(c.items) == 0 {
		return 0, false
	}
	var s float64
	for _, v := range c.items {
		s += float64(v)
	}
	return s / float64(len(c.items)), true
}

// Average is an alias of Avg.
func Average[T Number](c Collection[T]) (float64, bool) { return Avg(c) }

// AvgBy returns the mean of the values fn returns.
func AvgBy[T any, N Number](c Collection[T], fn func(T) N) (float64, bool) {
	return Avg(Map(c, fn))
}

// Median returns the median of the items: the middle item, or the mean of
// the two middle items for an even count. It returns false for an empty
// collection.
func Median[T Number](c Collection[T]) (float64, bool) {
	n := len(c.items)
	if n == 0 {
		return 0, false
	}
	sorted := slices.Clone(c.items)
	slices.Sort(sorted)
	mid := n / 2
	if n%2 == 1 {
		return float64(sorted[mid]), true
	}
	return (float64(sorted[mid-1]) + float64(sorted[mid])) / 2, true
}

// Mode returns the most frequent items, in first-seen order. It returns nil
// for an empty collection.
func Mode[T comparable](c Collection[T]) []T {
	counts := CountBy(c, func(v T) T { return v })
	best := 0
	for _, n := range counts.All() {
		best = max(best, n)
	}
	var out []T
	for v, n := range counts.All() {
		if n == best {
			out = append(out, v)
		}
	}
	return out
}
