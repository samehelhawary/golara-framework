package collection

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

func pred[T any](fns []func(T) bool) func(T) bool {
	if len(fns) == 0 || fns[0] == nil {
		return nil
	}
	return fns[0]
}

// First returns the first item, or the first item matching the optional
// predicate.
func (c Collection[T]) First(match ...func(T) bool) (T, bool) {
	p := pred(match)
	for _, v := range c.items {
		if p == nil || p(v) {
			return v, true
		}
	}
	var zero T
	return zero, false
}

// FirstOr returns the first (matching) item, or def when there is none.
func (c Collection[T]) FirstOr(def T, match ...func(T) bool) T {
	if v, ok := c.First(match...); ok {
		return v
	}
	return def
}

// FirstWhere returns the first item matching fn. It is First with a required
// predicate.
func (c Collection[T]) FirstWhere(fn func(T) bool) (T, bool) { return c.First(fn) }

// FirstOrFail returns the first (matching) item, or ErrItemNotFound.
func (c Collection[T]) FirstOrFail(match ...func(T) bool) (T, error) {
	if v, ok := c.First(match...); ok {
		return v, nil
	}
	var zero T
	return zero, ErrItemNotFound
}

// Last returns the last item, or the last item matching the optional
// predicate.
func (c Collection[T]) Last(match ...func(T) bool) (T, bool) {
	p := pred(match)
	for i := len(c.items) - 1; i >= 0; i-- {
		if p == nil || p(c.items[i]) {
			return c.items[i], true
		}
	}
	var zero T
	return zero, false
}

// LastOr returns the last (matching) item, or def when there is none.
func (c Collection[T]) LastOr(def T, match ...func(T) bool) T {
	if v, ok := c.Last(match...); ok {
		return v
	}
	return def
}

// Sole returns the only (matching) item. It returns ErrItemNotFound when no
// item matches and a *MultipleItemsFoundError when more than one does.
func (c Collection[T]) Sole(match ...func(T) bool) (T, error) {
	p := pred(match)
	var found T
	count := 0
	for _, v := range c.items {
		if p == nil || p(v) {
			if count == 0 {
				found = v
			}
			count++
		}
	}
	switch count {
	case 0:
		return found, ErrItemNotFound
	case 1:
		return found, nil
	default:
		var zero T
		return zero, &MultipleItemsFoundError{Count: count}
	}
}

func (c Collection[T]) countMatching(match []func(T) bool, limit int) int {
	p := pred(match)
	if p == nil {
		return len(c.items)
	}
	n := 0
	for _, v := range c.items {
		if p(v) {
			n++
			if n >= limit {
				return n
			}
		}
	}
	return n
}

// HasSole reports whether exactly one item (matching the optional predicate)
// exists.
func (c Collection[T]) HasSole(match ...func(T) bool) bool { return c.countMatching(match, 2) == 1 }

// HasMany reports whether more than one item (matching the optional
// predicate) exists.
func (c Collection[T]) HasMany(match ...func(T) bool) bool { return c.countMatching(match, 2) > 1 }

// ContainsOneItem is an alias of HasSole.
func (c Collection[T]) ContainsOneItem(match ...func(T) bool) bool { return c.HasSole(match...) }

// ContainsManyItems is an alias of HasMany.
func (c Collection[T]) ContainsManyItems(match ...func(T) bool) bool { return c.HasMany(match...) }

// Filter returns the items for which fn returns true.
func (c Collection[T]) Filter(fn func(T) bool) Collection[T] {
	out := make([]T, 0, len(c.items))
	for _, v := range c.items {
		if fn(v) {
			out = append(out, v)
		}
	}
	return Collection[T]{items: slices.Clip(out)}
}

// FilterIndexed is Filter with the item's index passed to fn.
func (c Collection[T]) FilterIndexed(fn func(v T, i int) bool) Collection[T] {
	out := make([]T, 0, len(c.items))
	for i, v := range c.items {
		if fn(v, i) {
			out = append(out, v)
		}
	}
	return Collection[T]{items: slices.Clip(out)}
}

// Reject returns the items for which fn returns false.
func (c Collection[T]) Reject(fn func(T) bool) Collection[T] {
	return c.Filter(func(v T) bool { return !fn(v) })
}

// Where is an alias of Filter, for parity with the source framework's
// where/whereStrict.
func (c Collection[T]) Where(fn func(T) bool) Collection[T] { return c.Filter(fn) }

// Partition splits the items into those that match fn and those that do not.
func (c Collection[T]) Partition(fn func(T) bool) (pass, fail Collection[T]) {
	var p, f []T
	for _, v := range c.items {
		if fn(v) {
			p = append(p, v)
		} else {
			f = append(f, v)
		}
	}
	return Collection[T]{items: p}, Collection[T]{items: f}
}

// Each calls fn for each item in order and stops when fn returns false. It
// returns the collection, for chaining.
func (c Collection[T]) Each(fn func(T) bool) Collection[T] {
	for _, v := range c.items {
		if !fn(v) {
			break
		}
	}
	return c
}

// EachIndexed is Each with the item's index passed to fn.
func (c Collection[T]) EachIndexed(fn func(v T, i int) bool) Collection[T] {
	for i, v := range c.items {
		if !fn(v, i) {
			break
		}
	}
	return c
}

// Every reports whether fn returns true for every item. It is true for an
// empty collection.
func (c Collection[T]) Every(fn func(T) bool) bool {
	for _, v := range c.items {
		if !fn(v) {
			return false
		}
	}
	return true
}

// ContainsFunc reports whether any item matches fn.
func (c Collection[T]) ContainsFunc(fn func(T) bool) bool { return slices.ContainsFunc(c.items, fn) }

// Some is an alias of ContainsFunc.
func (c Collection[T]) Some(fn func(T) bool) bool { return c.ContainsFunc(fn) }

// DoesntContainFunc reports whether no item matches fn.
func (c Collection[T]) DoesntContainFunc(fn func(T) bool) bool { return !c.ContainsFunc(fn) }

// SearchFunc returns the index of the first item matching fn.
func (c Collection[T]) SearchFunc(fn func(T) bool) (int, bool) {
	i := slices.IndexFunc(c.items, fn)
	return i, i >= 0
}

// AfterFunc returns the item after the first item matching fn.
func (c Collection[T]) AfterFunc(fn func(T) bool) (T, bool) {
	i := slices.IndexFunc(c.items, fn)
	if i < 0 || i == len(c.items)-1 {
		var zero T
		return zero, false
	}
	return c.items[i+1], true
}

// BeforeFunc returns the item before the first item matching fn.
func (c Collection[T]) BeforeFunc(fn func(T) bool) (T, bool) {
	i := slices.IndexFunc(c.items, fn)
	if i <= 0 {
		var zero T
		return zero, false
	}
	return c.items[i-1], true
}

// Slice returns a portion of the collection with the semantics of PHP's
// array_slice: a negative offset counts from the end, an omitted length
// means "to the end", and a negative length stops that many items before the
// end.
func (c Collection[T]) Slice(offset int, length ...int) Collection[T] {
	start, end := sliceBounds(len(c.items), offset, length...)
	return Collection[T]{items: slices.Clone(c.items[start:end])}
}

func sliceBounds(n, offset int, length ...int) (start, end int) {
	start = offset
	if start < 0 {
		start = max(n+start, 0)
	}
	if start > n {
		start = n
	}
	end = n
	if len(length) > 0 {
		l := length[0]
		if l < 0 {
			end = n + l
		} else if start+l < n {
			end = start + l
		}
	}
	if end < start {
		end = start
	}
	return start, end
}

// Take returns the first n items, or the last -n items when n is negative.
func (c Collection[T]) Take(n int) Collection[T] {
	if n < 0 {
		return c.Slice(n, -n)
	}
	return c.Slice(0, n)
}

// TakeWhile returns items from the start for as long as fn returns true.
func (c Collection[T]) TakeWhile(fn func(T) bool) Collection[T] {
	i := slices.IndexFunc(c.items, func(v T) bool { return !fn(v) })
	if i < 0 {
		return c.Clone()
	}
	return Collection[T]{items: slices.Clone(c.items[:i])}
}

// TakeUntil returns items from the start until fn returns true.
func (c Collection[T]) TakeUntil(fn func(T) bool) Collection[T] {
	i := slices.IndexFunc(c.items, fn)
	if i < 0 {
		return c.Clone()
	}
	return Collection[T]{items: slices.Clone(c.items[:i])}
}

// Skip returns the items after the first n.
func (c Collection[T]) Skip(n int) Collection[T] {
	if n < 0 {
		n = 0
	}
	return c.Slice(n)
}

// SkipWhile skips items while fn returns true and returns the rest.
func (c Collection[T]) SkipWhile(fn func(T) bool) Collection[T] {
	i := slices.IndexFunc(c.items, func(v T) bool { return !fn(v) })
	if i < 0 {
		return Collection[T]{}
	}
	return Collection[T]{items: slices.Clone(c.items[i:])}
}

// SkipUntil skips items until fn returns true and returns the rest.
func (c Collection[T]) SkipUntil(fn func(T) bool) Collection[T] {
	i := slices.IndexFunc(c.items, fn)
	if i < 0 {
		return Collection[T]{}
	}
	return Collection[T]{items: slices.Clone(c.items[i:])}
}

// ForPage returns the items of a page, with 1-based page numbers.
func (c Collection[T]) ForPage(page, perPage int) Collection[T] {
	offset := max((page-1)*perPage, 0)
	return c.Slice(offset, perPage)
}

// Nth returns every step-th item, starting at offset (negative counts from
// the end). It panics when step < 1.
func (c Collection[T]) Nth(step int, offset ...int) Collection[T] {
	if step < 1 {
		panic("collection: Nth step value must be at least 1")
	}
	off := 0
	if len(offset) > 0 {
		off = offset[0]
	}
	start, end := sliceBounds(len(c.items), off)
	out := make([]T, 0, (end-start+step-1)/step)
	for i := start; i < end; i += step {
		out = append(out, c.items[i])
	}
	return Collection[T]{items: out}
}

// Reverse returns the items in reverse order.
func (c Collection[T]) Reverse() Collection[T] {
	out := slices.Clone(c.items)
	slices.Reverse(out)
	return Collection[T]{items: out}
}

// Pad returns the collection padded with value to size items, on the right
// for a positive size and on the left for a negative size, like PHP's
// array_pad.
func (c Collection[T]) Pad(size int, value T) Collection[T] {
	n := len(c.items)
	abs := size
	if abs < 0 {
		abs = -abs
	}
	if abs <= n {
		return c.Clone()
	}
	out := make([]T, abs)
	if size > 0 {
		copy(out, c.items)
		for i := n; i < abs; i++ {
			out[i] = value
		}
	} else {
		for i := range abs - n {
			out[i] = value
		}
		copy(out[abs-n:], c.items)
	}
	return Collection[T]{items: out}
}

// Multiply returns the items repeated n times.
func (c Collection[T]) Multiply(n int) Collection[T] {
	if n < 1 {
		return Collection[T]{}
	}
	return Collection[T]{items: slices.Repeat(c.items, n)}
}

// Concat returns the items followed by the items of each list.
func (c Collection[T]) Concat(lists ...[]T) Collection[T] {
	return Collection[T]{items: slices.Concat(append([][]T{c.items}, lists...)...)}
}

// Merge is an alias of Concat: merging lists appends them.
func (c Collection[T]) Merge(lists ...[]T) Collection[T] { return c.Concat(lists...) }

// Union returns the items followed by the items of other whose index is past
// the end of the collection, like PHP's + operator on lists.
func (c Collection[T]) Union(other []T) Collection[T] {
	if len(other) <= len(c.items) {
		return c.Clone()
	}
	return Collection[T]{items: slices.Concat(c.items, other[len(c.items):])}
}

// Replace returns a copy with the items at the given indexes replaced.
// Indexes past the end are appended in ascending order.
func (c Collection[T]) Replace(replacements map[int]T) Collection[T] {
	out := slices.Clone(c.items)
	var extra []int
	for i, v := range replacements {
		if i >= 0 && i < len(out) {
			out[i] = v
		} else if i >= len(out) {
			extra = append(extra, i)
		}
	}
	slices.Sort(extra)
	for _, i := range extra {
		out = append(out, replacements[i])
	}
	return Collection[T]{items: out}
}

// Except returns the collection without the items at the given indexes.
func (c Collection[T]) Except(indexes ...int) Collection[T] {
	skip := make(map[int]struct{}, len(indexes))
	for _, i := range indexes {
		skip[i] = struct{}{}
	}
	return c.FilterIndexed(func(_ T, i int) bool { _, ok := skip[i]; return !ok })
}

// Only returns the items at the given indexes, in collection order.
func (c Collection[T]) Only(indexes ...int) Collection[T] {
	keep := make(map[int]struct{}, len(indexes))
	for _, i := range indexes {
		keep[i] = struct{}{}
	}
	return c.FilterIndexed(func(_ T, i int) bool { _, ok := keep[i]; return ok })
}

// SortFunc returns the items sorted by cmp, which returns a negative number
// when a < b, zero when equal and a positive number when a > b. The sort is
// stable. Combine keys with cmp.Or for the source framework's multi-column
// sortBy.
func (c Collection[T]) SortFunc(cmp func(a, b T) int) Collection[T] {
	out := slices.Clone(c.items)
	slices.SortStableFunc(out, cmp)
	return Collection[T]{items: out}
}

// SortDescFunc returns the items sorted by cmp in descending order.
func (c Collection[T]) SortDescFunc(cmp func(a, b T) int) Collection[T] {
	return c.SortFunc(func(a, b T) int { return cmp(b, a) })
}

// Shuffle returns the items in random order. Pass a *rand.Rand for a
// reproducible order.
func (c Collection[T]) Shuffle(r ...*rand.Rand) Collection[T] {
	out := slices.Clone(c.items)
	swap := func(i, j int) { out[i], out[j] = out[j], out[i] }
	if len(r) > 0 && r[0] != nil {
		r[0].Shuffle(len(out), swap)
	} else {
		rand.Shuffle(len(out), swap)
	}
	return Collection[T]{items: out}
}

func intN(r []*rand.Rand, n int) int {
	if len(r) > 0 && r[0] != nil {
		return r[0].IntN(n)
	}
	return rand.IntN(n)
}

// Random returns a random item. It returns false for an empty collection.
func (c Collection[T]) Random(r ...*rand.Rand) (T, bool) {
	if len(c.items) == 0 {
		var zero T
		return zero, false
	}
	return c.items[intN(r, len(c.items))], true
}

// RandomN returns n distinct random items, in collection order. It returns an
// error when n is larger than the collection.
func (c Collection[T]) RandomN(n int, r ...*rand.Rand) (Collection[T], error) {
	if n < 0 || n > len(c.items) {
		return Collection[T]{}, &RandomCountError{Requested: n, Available: len(c.items)}
	}
	// Partial Fisher-Yates over the indexes, then restore collection order.
	idx := make([]int, len(c.items))
	for i := range idx {
		idx[i] = i
	}
	for i := range n {
		j := i + intN(r, len(idx)-i)
		idx[i], idx[j] = idx[j], idx[i]
	}
	picked := idx[:n]
	slices.Sort(picked)
	out := make([]T, n)
	for i, j := range picked {
		out[i] = c.items[j]
	}
	return Collection[T]{items: out}, nil
}

// RandomCountError is returned by RandomN when more items are requested than
// the collection holds.
type RandomCountError struct {
	Requested, Available int
}

func (e *RandomCountError) Error() string {
	return "collection: requested " + itoa(e.Requested) + " items, but there are only " + itoa(e.Available) + " items available"
}

// ImplodeFunc joins the result of fn for each item with sep.
func (c Collection[T]) ImplodeFunc(sep string, fn func(T) string) string {
	var b strings.Builder
	for i, v := range c.items {
		if i > 0 {
			b.WriteString(sep)
		}
		b.WriteString(fn(v))
	}
	return b.String()
}

// Percentage returns the percentage of items matching fn, rounded to
// precision decimals (default 2). It returns false for an empty collection.
func (c Collection[T]) Percentage(fn func(T) bool, precision ...int) (float64, bool) {
	if len(c.items) == 0 {
		return 0, false
	}
	p := 2
	if len(precision) > 0 {
		p = precision[0]
	}
	n := 0
	for _, v := range c.items {
		if fn(v) {
			n++
		}
	}
	return roundTo(float64(n)/float64(len(c.items))*100, p), true
}

func roundTo(x float64, precision int) float64 {
	pow := math.Pow(10, float64(precision))
	return math.Round(x*pow) / pow
}

// Tap calls fn with the collection and returns the collection.
func (c Collection[T]) Tap(fn func(Collection[T])) Collection[T] {
	fn(c)
	return c
}

// Pipe passes the collection to fn and returns its result. Use the package
// function Pipe when fn returns another type.
func (c Collection[T]) Pipe(fn func(Collection[T]) Collection[T]) Collection[T] { return fn(c) }

// PipeThrough passes the collection through each function in turn.
func (c Collection[T]) PipeThrough(fns ...func(Collection[T]) Collection[T]) Collection[T] {
	for _, fn := range fns {
		c = fn(c)
	}
	return c
}

// When applies fn when cond is true, otherwise the optional fallback. With
// neither applied it returns the collection unchanged.
func (c Collection[T]) When(cond bool, fn func(Collection[T]) Collection[T], fallback ...func(Collection[T]) Collection[T]) Collection[T] {
	if cond {
		return fn(c)
	}
	if len(fallback) > 0 && fallback[0] != nil {
		return fallback[0](c)
	}
	return c
}

// Unless applies fn when cond is false, otherwise the optional fallback.
func (c Collection[T]) Unless(cond bool, fn func(Collection[T]) Collection[T], fallback ...func(Collection[T]) Collection[T]) Collection[T] {
	return c.When(!cond, fn, fallback...)
}

// WhenEmpty applies fn when the collection is empty.
func (c Collection[T]) WhenEmpty(fn func(Collection[T]) Collection[T], fallback ...func(Collection[T]) Collection[T]) Collection[T] {
	return c.When(c.IsEmpty(), fn, fallback...)
}

// WhenNotEmpty applies fn when the collection is not empty.
func (c Collection[T]) WhenNotEmpty(fn func(Collection[T]) Collection[T], fallback ...func(Collection[T]) Collection[T]) Collection[T] {
	return c.When(c.IsNotEmpty(), fn, fallback...)
}

// UnlessEmpty applies fn unless the collection is empty.
func (c Collection[T]) UnlessEmpty(fn func(Collection[T]) Collection[T], fallback ...func(Collection[T]) Collection[T]) Collection[T] {
	return c.WhenNotEmpty(fn, fallback...)
}

// UnlessNotEmpty applies fn unless the collection is not empty.
func (c Collection[T]) UnlessNotEmpty(fn func(Collection[T]) Collection[T], fallback ...func(Collection[T]) Collection[T]) Collection[T] {
	return c.WhenEmpty(fn, fallback...)
}
