package collection

import (
	"fmt"
	"slices"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// Map returns the result of fn for each item.
func Map[T, U any](c Collection[T], fn func(T) U) Collection[U] {
	out := make([]U, len(c.items))
	for i, v := range c.items {
		out[i] = fn(v)
	}
	return Collection[U]{items: out}
}

// MapIndexed is Map with the item's index passed to fn.
func MapIndexed[T, U any](c Collection[T], fn func(v T, i int) U) Collection[U] {
	out := make([]U, len(c.items))
	for i, v := range c.items {
		out[i] = fn(v, i)
	}
	return Collection[U]{items: out}
}

// MapInto is an alias of Map, the counterpart of the source framework's
// mapInto, which constructs a class from each item.
func MapInto[T, U any](c Collection[T], ctor func(T) U) Collection[U] { return Map(c, ctor) }

// FlatMap maps each item to a slice and concatenates the results.
func FlatMap[T, U any](c Collection[T], fn func(T) []U) Collection[U] {
	var out []U
	for _, v := range c.items {
		out = append(out, fn(v)...)
	}
	return Collection[U]{items: out}
}

// Pluck extracts a value from each item. It is Map under the source
// framework's name.
func Pluck[T, V any](c Collection[T], value func(T) V) Collection[V] { return Map(c, value) }

// PluckWithKeys extracts a value and a key from each item. A repeated key
// keeps its first position and its last value.
func PluckWithKeys[T any, K comparable, V any](c Collection[T], value func(T) V, key func(T) K) *omap.Map[K, V] {
	m := omap.New[K, V](len(c.items))
	for _, v := range c.items {
		m.Set(key(v), value(v))
	}
	return m
}

// MapWithKeys builds an ordered map from the key/value pair fn returns for
// each item. A repeated key keeps its first position and its last value.
func MapWithKeys[T any, K comparable, V any](c Collection[T], fn func(T) (K, V)) *omap.Map[K, V] {
	m := omap.New[K, V](len(c.items))
	for _, v := range c.items {
		k, val := fn(v)
		m.Set(k, val)
	}
	return m
}

// MapToDictionary groups the values fn returns by the keys it returns.
func MapToDictionary[T any, K comparable, V any](c Collection[T], fn func(T) (K, V)) *omap.Map[K, []V] {
	keys, groups := groupInto(c.items, func(v T) (K, V) { return fn(v) })
	m := omap.New[K, []V](len(keys))
	for i, k := range keys {
		m.Set(k, groups[i])
	}
	return m
}

// MapToGroups is MapToDictionary with each group wrapped in a Collection.
func MapToGroups[T any, K comparable, V any](c Collection[T], fn func(T) (K, V)) *omap.Map[K, Collection[V]] {
	keys, groups := groupInto(c.items, func(v T) (K, V) { return fn(v) })
	m := omap.New[K, Collection[V]](len(keys))
	for i, k := range keys {
		m.Set(k, Collection[V]{items: groups[i]})
	}
	return m
}

// groupInto groups values by key in first-seen key order. It makes one map
// lookup per item and stores every group in one shared backing array, so the
// allocation count does not grow with the number of groups. Each group is
// capped, so appending to one never overwrites its neighbour.
func groupInto[T any, K comparable, V any](items []T, fn func(T) (K, V)) ([]K, [][]V) {
	index := make(map[K]int)
	var keys []K
	var counts []int
	groupOf := make([]int, len(items))
	values := make([]V, len(items))
	for n, item := range items {
		k, v := fn(item)
		i, ok := index[k]
		if !ok {
			i = len(keys)
			index[k] = i
			keys = append(keys, k)
			counts = append(counts, 0)
		}
		counts[i]++
		groupOf[n] = i
		values[n] = v
	}
	backing := make([]V, len(items))
	groups := make([][]V, len(keys))
	offset := 0
	for i, c := range counts {
		groups[i] = backing[offset : offset : offset+c]
		offset += c
	}
	for n, v := range values {
		g := groupOf[n]
		groups[g] = append(groups[g], v)
	}
	return keys, groups
}

// GroupBy groups the items by the key fn returns, in first-seen key order.
func GroupBy[T any, K comparable](c Collection[T], key func(T) K) *omap.Map[K, Collection[T]] {
	return MapToGroups(c, func(v T) (K, T) { return key(v), v })
}

// GroupByMany groups the items by several keys: an item appears in the group
// of every key fn returns, as with the source framework's array-returning
// groupBy callback.
func GroupByMany[T any, K comparable](c Collection[T], keys func(T) []K) *omap.Map[K, Collection[T]] {
	index := make(map[K]int)
	var order []K
	var groups [][]T
	for _, item := range c.items {
		for _, k := range keys(item) {
			i, ok := index[k]
			if !ok {
				i = len(order)
				index[k] = i
				order = append(order, k)
				groups = append(groups, nil)
			}
			groups[i] = append(groups[i], item)
		}
	}
	m := omap.New[K, Collection[T]](len(order))
	for i, k := range order {
		m.Set(k, Collection[T]{items: groups[i]})
	}
	return m
}

// KeyBy keys the items by the key fn returns. A repeated key keeps its first
// position and its last item.
func KeyBy[T any, K comparable](c Collection[T], key func(T) K) *omap.Map[K, T] {
	return MapWithKeys(c, func(v T) (K, T) { return key(v), v })
}

// CountBy counts the items per key, in first-seen key order.
func CountBy[T any, K comparable](c Collection[T], key func(T) K) *omap.Map[K, int] {
	index := make(map[K]int)
	var keys []K
	var counts []int
	for _, v := range c.items {
		k := key(v)
		i, ok := index[k]
		if !ok {
			i = len(keys)
			index[k] = i
			keys = append(keys, k)
			counts = append(counts, 0)
		}
		counts[i]++
	}
	m := omap.New[K, int](len(keys))
	for i, k := range keys {
		m.Set(k, counts[i])
	}
	return m
}

// Reduce folds the items into a single value, starting from initial.
func Reduce[T, R any](c Collection[T], fn func(acc R, v T) R, initial R) R {
	acc := initial
	for _, v := range c.items {
		acc = fn(acc, v)
	}
	return acc
}

// ReduceIndexed is Reduce with the item's index passed to fn, the
// counterpart of the source framework's reduceWithKeys.
func ReduceIndexed[T, R any](c Collection[T], fn func(acc R, v T, i int) R, initial R) R {
	acc := initial
	for i, v := range c.items {
		acc = fn(acc, v, i)
	}
	return acc
}

// Pipe passes the collection to fn and returns its result, of any type.
func Pipe[T, R any](c Collection[T], fn func(Collection[T]) R) R { return fn(c) }

// Pair holds two values, as produced by ZipPairs.
type Pair[A, B any] struct {
	First  A
	Second B
}

// Zip merges the collection with each list by index: item i of the result
// holds item i of the collection followed by item i of each list. The result
// has as many items as the collection; missing values are the zero value.
func Zip[T any](c Collection[T], lists ...[]T) Collection[Collection[T]] {
	out := make([]Collection[T], len(c.items))
	for i, v := range c.items {
		row := make([]T, 1+len(lists))
		row[0] = v
		for j, l := range lists {
			if i < len(l) {
				row[j+1] = l[i]
			}
		}
		out[i] = Collection[T]{items: row}
	}
	return Collection[Collection[T]]{items: out}
}

// ZipPairs merges the collection with a list of another type by index.
func ZipPairs[T, U any](c Collection[T], other []U) Collection[Pair[T, U]] {
	out := make([]Pair[T, U], len(c.items))
	for i, v := range c.items {
		out[i].First = v
		if i < len(other) {
			out[i].Second = other[i]
		}
	}
	return Collection[Pair[T, U]]{items: out}
}

// Combine uses the collection's items as keys for values. It returns an
// error when the counts differ.
func Combine[K comparable, V any](keys Collection[K], values []V) (*omap.Map[K, V], error) {
	if len(keys.items) != len(values) {
		return nil, fmt.Errorf("collection: Combine needs as many keys (%d) as values (%d)", len(keys.items), len(values))
	}
	m := omap.New[K, V](len(values))
	for i, k := range keys.items {
		m.Set(k, values[i])
	}
	return m, nil
}

// CrossJoin returns the cartesian product of the collection and the lists.
func CrossJoin[T any](c Collection[T], lists ...[]T) Collection[[]T] {
	result := [][]T{{}}
	for _, list := range append([][]T{c.items}, lists...) {
		next := make([][]T, 0, len(result)*len(list))
		for _, prefix := range result {
			for _, v := range list {
				row := make([]T, len(prefix)+1)
				copy(row, prefix)
				row[len(prefix)] = v
				next = append(next, row)
			}
		}
		result = next
	}
	return Collection[[]T]{items: result}
}

// Collapse concatenates a collection of collections into one.
func Collapse[T any](c Collection[Collection[T]]) Collection[T] {
	n := 0
	for _, inner := range c.items {
		n += len(inner.items)
	}
	out := make([]T, 0, n)
	for _, inner := range c.items {
		out = append(out, inner.items...)
	}
	return Collection[T]{items: out}
}

// CollapseSlices concatenates a collection of slices into one.
func CollapseSlices[T any](c Collection[[]T]) Collection[T] {
	return Collection[T]{items: slices.Concat(c.items...)}
}

// Flatten flattens nested []any, map[string]any and Collection[any] values
// into a single list. depth limits how many levels are flattened; omit it to
// flatten fully. Map values are taken in key order, since Go maps are
// unordered.
func Flatten(c Collection[any], depth ...int) Collection[any] {
	d := -1
	if len(depth) > 0 {
		d = depth[0]
	}
	var out []any
	flattenInto(&out, c.items, d)
	return Collection[any]{items: out}
}

func flattenInto(out *[]any, items []any, depth int) {
	for _, item := range items {
		inner, ok := nestedValues(item)
		switch {
		case !ok:
			*out = append(*out, item)
		case depth == 1:
			*out = append(*out, inner...)
		default:
			flattenInto(out, inner, depth-1)
		}
	}
}

func nestedValues(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case Collection[any]:
		return t.items, true
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		vals := make([]any, len(keys))
		for i, k := range keys {
			vals[i] = t[k]
		}
		return vals, true
	}
	return nil, false
}

// OfType returns the items whose dynamic type is U, the counterpart of the
// source framework's whereInstanceOf.
func OfType[U, T any](c Collection[T]) Collection[U] {
	var out []U
	for _, v := range c.items {
		if u, ok := any(v).(U); ok {
			out = append(out, u)
		}
	}
	return Collection[U]{items: out}
}

// EnsureError is returned by Ensure when an item has the wrong type.
type EnsureError struct {
	Index int
	Value any
}

func (e *EnsureError) Error() string {
	return fmt.Sprintf("collection: item %d has unexpected type %T", e.Index, e.Value)
}

// Ensure converts every item to U, and returns an *EnsureError for the first
// item whose dynamic type is not U.
func Ensure[U, T any](c Collection[T]) (Collection[U], error) {
	out := make([]U, len(c.items))
	for i, v := range c.items {
		u, ok := any(v).(U)
		if !ok {
			return Collection[U]{}, &EnsureError{Index: i, Value: v}
		}
		out[i] = u
	}
	return Collection[U]{items: out}, nil
}

// Chunk splits the collection into chunks of size items. A size below 1
// returns an empty collection.
func Chunk[T any](c Collection[T], size int) Collection[Collection[T]] {
	if size < 1 || len(c.items) == 0 {
		return Collection[Collection[T]]{}
	}
	out := make([]Collection[T], 0, (len(c.items)+size-1)/size)
	for chunk := range slices.Chunk(c.items, size) {
		out = append(out, Collection[T]{items: slices.Clone(chunk)})
	}
	return Collection[Collection[T]]{items: out}
}

// Sliding returns windows of size items, each starting step items after the
// previous one (default 1). It panics when size or step is below 1.
func Sliding[T any](c Collection[T], size int, step ...int) Collection[Collection[T]] {
	s := 1
	if len(step) > 0 {
		s = step[0]
	}
	if size < 1 {
		panic("collection: Sliding size value must be at least 1")
	}
	if s < 1 {
		panic("collection: Sliding step value must be at least 1")
	}
	n := len(c.items)
	if n < size {
		return Collection[Collection[T]]{}
	}
	count := (n-size)/s + 1
	out := make([]Collection[T], count)
	for i := range count {
		out[i] = Collection[T]{items: slices.Clone(c.items[i*s : i*s+size])}
	}
	return Collection[Collection[T]]{items: out}
}

// Split divides the collection into n groups as evenly as possible, with the
// earlier groups one item larger. It panics when n < 1.
func Split[T any](c Collection[T], n int) Collection[Collection[T]] {
	if n < 1 {
		panic("collection: Split number of groups must be at least 1")
	}
	total := len(c.items)
	if total == 0 {
		return Collection[Collection[T]]{}
	}
	size, remain := total/n, total%n
	out := make([]Collection[T], 0, min(n, total))
	start := 0
	for i := range n {
		sz := size
		if i < remain {
			sz++
		}
		if sz == 0 {
			continue
		}
		out = append(out, Collection[T]{items: slices.Clone(c.items[start : start+sz])})
		start += sz
	}
	return Collection[Collection[T]]{items: out}
}

// SplitIn divides the collection into n groups, filling each group fully
// before starting the next. It panics when n < 1.
func SplitIn[T any](c Collection[T], n int) Collection[Collection[T]] {
	if n < 1 {
		panic("collection: SplitIn number of groups must be at least 1")
	}
	return Chunk(c, (len(c.items)+n-1)/n)
}

// ChunkWhile splits the collection into runs: an item joins the current
// chunk while fn, given the item and the chunk so far, returns true.
func ChunkWhile[T any](c Collection[T], fn func(v T, chunk Collection[T]) bool) Collection[Collection[T]] {
	if len(c.items) == 0 {
		return Collection[Collection[T]]{}
	}
	var out []Collection[T]
	current := []T{c.items[0]}
	for _, v := range c.items[1:] {
		if fn(v, Collection[T]{items: current}) {
			current = append(current, v)
			continue
		}
		out = append(out, Collection[T]{items: current})
		current = []T{v}
	}
	out = append(out, Collection[T]{items: current})
	return Collection[Collection[T]]{items: out}
}

// ChunkBy splits the collection into runs of consecutive items with the same
// key.
func ChunkBy[T any, K comparable](c Collection[T], key func(T) K) Collection[Collection[T]] {
	if len(c.items) == 0 {
		return Collection[Collection[T]]{}
	}
	var out []Collection[T]
	start := 0
	prev := key(c.items[0])
	for i := 1; i < len(c.items); i++ {
		k := key(c.items[i])
		if k != prev {
			out = append(out, Collection[T]{items: slices.Clone(c.items[start:i])})
			start, prev = i, k
		}
	}
	out = append(out, Collection[T]{items: slices.Clone(c.items[start:])})
	return Collection[Collection[T]]{items: out}
}

// Join joins strings with glue, using finalGlue before the last item when
// given: Join(c, ", ", " and ") gives "a, b and c".
func Join(c Collection[string], glue string, finalGlue ...string) string {
	n := len(c.items)
	if len(finalGlue) == 0 || n < 2 {
		return Implode(c, glue)
	}
	return Implode(Collection[string]{items: c.items[:n-1]}, glue) + finalGlue[0] + c.items[n-1]
}

// Implode joins strings with sep.
func Implode(c Collection[string], sep string) string {
	return c.ImplodeFunc(sep, func(s string) string { return s })
}
