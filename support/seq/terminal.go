package seq

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// ErrItemNotFound is returned by [FirstOrFail] and [Sole] when no item
// matches.
var ErrItemNotFound = errors.New("item not found")

// MultipleItemsFoundError is returned by [Sole] when more than one item
// matches. Count is the number of matches seen, which is at most 2 because
// Sole stops at the second.
type MultipleItemsFoundError struct {
	Count int
}

func (e *MultipleItemsFoundError) Error() string {
	return fmt.Sprintf("%d items were found", e.Count)
}

// Collect reads s into a slice.
func Collect[T any](s iter.Seq[T]) []T {
	return slices.Collect(s)
}

// CollectMap reads s into an insertion-ordered map. A repeated key keeps its
// first position and takes the last value.
func CollectMap[K comparable, V any](s iter.Seq2[K, V]) *omap.Map[K, V] {
	m := omap.New[K, V](0)
	for k, v := range s {
		m.Set(k, v)
	}
	return m
}

// Each calls fn for every item until fn returns false.
func Each[T any](s iter.Seq[T], fn func(T) bool) {
	for v := range s {
		if !fn(v) {
			return
		}
	}
}

// Reduce folds s into a single value, starting from initial.
func Reduce[T, A any](s iter.Seq[T], initial A, fn func(acc A, v T) A) A {
	acc := initial
	for v := range s {
		acc = fn(acc, v)
	}
	return acc
}

// Count returns the number of items in s.
func Count[T any](s iter.Seq[T]) int {
	n := 0
	for range s {
		n++
	}
	return n
}

// CountBy counts the items of s by key(item), in first-seen key order.
func CountBy[T any, K comparable](s iter.Seq[T], key func(T) K) *omap.Map[K, int] {
	m := omap.New[K, int](0)
	for v := range s {
		k := key(v)
		m.Set(k, m.GetOr(k, 0)+1)
	}
	return m
}

// IsEmpty reports whether s has no items. It pulls at most one.
func IsEmpty[T any](s iter.Seq[T]) bool {
	for range s {
		return false
	}
	return true
}

// IsNotEmpty reports whether s has at least one item. It pulls at most one.
func IsNotEmpty[T any](s iter.Seq[T]) bool { return !IsEmpty(s) }

// ContainsOneItem reports whether s has exactly one item. It pulls at most two.
func ContainsOneItem[T any](s iter.Seq[T]) bool { return Count(Take(s, 2)) == 1 }

// ContainsManyItems reports whether s has more than one item. It pulls at
// most two.
func ContainsManyItems[T any](s iter.Seq[T]) bool { return Count(Take(s, 2)) == 2 }

// First returns the first item of s.
func First[T any](s iter.Seq[T]) (T, bool) {
	for v := range s {
		return v, true
	}
	var zero T
	return zero, false
}

// FirstFunc returns the first item for which pred returns true.
func FirstFunc[T any](s iter.Seq[T], pred func(T) bool) (T, bool) {
	return First(Filter(s, pred))
}

// FirstOrFail returns the first item for which pred returns true, or
// [ErrItemNotFound]. A nil pred matches every item.
func FirstOrFail[T any](s iter.Seq[T], pred func(T) bool) (T, error) {
	if pred != nil {
		s = Filter(s, pred)
	}
	if v, ok := First(s); ok {
		return v, nil
	}
	var zero T
	return zero, ErrItemNotFound
}

// Last returns the last item of s.
func Last[T any](s iter.Seq[T]) (T, bool) {
	var last T
	found := false
	for v := range s {
		last, found = v, true
	}
	return last, found
}

// LastFunc returns the last item for which pred returns true.
func LastFunc[T any](s iter.Seq[T], pred func(T) bool) (T, bool) {
	return Last(Filter(s, pred))
}

// Sole returns the only item for which pred returns true. It returns
// [ErrItemNotFound] when none matches and a [*MultipleItemsFoundError] when
// more than one does, stopping at the second match. A nil pred matches every
// item.
func Sole[T any](s iter.Seq[T], pred func(T) bool) (T, error) {
	if pred != nil {
		s = Filter(s, pred)
	}
	var zero T
	items := Collect(Take(s, 2))
	switch len(items) {
	case 0:
		return zero, ErrItemNotFound
	case 1:
		return items[0], nil
	default:
		return zero, &MultipleItemsFoundError{Count: len(items)}
	}
}

// HasSole reports whether exactly one item matches pred (all items when pred
// is nil). It stops at the second match.
func HasSole[T any](s iter.Seq[T], pred func(T) bool) bool {
	_, err := Sole(s, pred)
	return err == nil
}

// Contains reports whether s contains v. It stops at the first match.
func Contains[T comparable](s iter.Seq[T], v T) bool {
	return ContainsFunc(s, func(item T) bool { return item == v })
}

// ContainsFunc reports whether pred returns true for any item. It is the
// same as [Some].
func ContainsFunc[T any](s iter.Seq[T], pred func(T) bool) bool {
	_, ok := FirstFunc(s, pred)
	return ok
}

// DoesntContain reports whether s does not contain v.
func DoesntContain[T comparable](s iter.Seq[T], v T) bool { return !Contains(s, v) }

// Some reports whether pred returns true for any item. It stops at the first.
func Some[T any](s iter.Seq[T], pred func(T) bool) bool { return ContainsFunc(s, pred) }

// Every reports whether pred returns true for every item. It stops at the
// first failure. An empty sequence returns true.
func Every[T any](s iter.Seq[T], pred func(T) bool) bool {
	for v := range s {
		if !pred(v) {
			return false
		}
	}
	return true
}

// Search returns the 0-based index of the first item for which pred returns
// true.
func Search[T any](s iter.Seq[T], pred func(T) bool) (int, bool) {
	i := 0
	for v := range s {
		if pred(v) {
			return i, true
		}
		i++
	}
	return -1, false
}

// Index returns the 0-based index of the first item equal to v.
func Index[T comparable](s iter.Seq[T], v T) (int, bool) {
	return Search(s, func(item T) bool { return item == v })
}

// Before returns the item just before the first one equal to v.
func Before[T comparable](s iter.Seq[T], v T) (T, bool) {
	return BeforeFunc(s, func(item T) bool { return item == v })
}

// BeforeFunc returns the item just before the first one for which pred
// returns true.
func BeforeFunc[T any](s iter.Seq[T], pred func(T) bool) (T, bool) {
	var prev, zero T
	havePrev := false
	for v := range s {
		if pred(v) {
			if havePrev {
				return prev, true
			}
			return zero, false
		}
		prev, havePrev = v, true
	}
	return zero, false
}

// After returns the item just after the first one equal to v.
func After[T comparable](s iter.Seq[T], v T) (T, bool) {
	return AfterFunc(s, func(item T) bool { return item == v })
}

// AfterFunc returns the item just after the first one for which pred returns
// true.
func AfterFunc[T any](s iter.Seq[T], pred func(T) bool) (T, bool) {
	found := false
	for v := range s {
		if found {
			return v, true
		}
		found = pred(v)
	}
	var zero T
	return zero, false
}

// Sum returns the sum of the items of s.
func Sum[T Number](s iter.Seq[T]) T {
	var total T
	for v := range s {
		total += v
	}
	return total
}

// Avg returns the mean of the items of s, or false when s is empty.
func Avg[T Number](s iter.Seq[T]) (float64, bool) {
	var total float64
	n := 0
	for v := range s {
		total += float64(v)
		n++
	}
	if n == 0 {
		return 0, false
	}
	return total / float64(n), true
}

// Min returns the smallest item of s, or false when s is empty.
func Min[T cmp.Ordered](s iter.Seq[T]) (T, bool) {
	return extreme(s, func(a, b T) bool { return cmp.Less(a, b) })
}

// Max returns the largest item of s, or false when s is empty.
func Max[T cmp.Ordered](s iter.Seq[T]) (T, bool) {
	return extreme(s, func(a, b T) bool { return cmp.Less(b, a) })
}

func extreme[T any](s iter.Seq[T], better func(a, b T) bool) (T, bool) {
	var best T
	found := false
	for v := range s {
		if !found || better(v, best) {
			best, found = v, true
		}
	}
	return best, found
}

// Implode joins the strings of s with glue.
func Implode(s iter.Seq[string], glue string) string {
	var b strings.Builder
	first := true
	for v := range s {
		if !first {
			b.WriteString(glue)
		}
		b.WriteString(v)
		first = false
	}
	return b.String()
}

// Join joins the strings of s with glue, using finalGlue before the last
// one: Join(Of("a", "b", "c"), ", ", " and ") is "a, b and c".
func Join(s iter.Seq[string], glue, finalGlue string) string {
	items := Collect(s)
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], glue) + finalGlue + items[len(items)-1]
}
