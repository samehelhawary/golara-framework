package arr

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
)

// Errors returned by Sole and Random.
var (
	ErrItemNotFound       = errors.New("arr: item not found")
	ErrMultipleItemsFound = errors.New("arr: multiple items found")
	ErrNotEnoughItems     = errors.New("arr: not enough items")
)

func mapKeys[K comparable, V any](m map[K]V) iter.Seq[K] { return maps.Keys(m) }

// First returns the first element matching pred, or the first element when
// pred is nil.
func First[T any](s []T, pred func(T, int) bool) (T, bool) {
	for i, v := range s {
		if pred == nil || pred(v, i) {
			return v, true
		}
	}
	var zero T
	return zero, false
}

// Last returns the last element matching pred, or the last element when
// pred is nil.
func Last[T any](s []T, pred func(T, int) bool) (T, bool) {
	for i := len(s) - 1; i >= 0; i-- {
		if pred == nil || pred(s[i], i) {
			return s[i], true
		}
	}
	var zero T
	return zero, false
}

// Sole returns the only element matching pred (or the only element when
// pred is nil).
func Sole[T any](s []T, pred func(T, int) bool) (T, error) {
	var found T
	n := 0
	for i, v := range s {
		if pred == nil || pred(v, i) {
			found = v
			n++
			if n > 1 {
				var zero T
				return zero, fmt.Errorf("%w: %d items", ErrMultipleItemsFound, n)
			}
		}
	}
	if n == 0 {
		return found, ErrItemNotFound
	}
	return found, nil
}

// Take returns the first limit elements, or the last -limit elements when
// limit is negative. The result shares storage with s.
func Take[T any](s []T, limit int) []T {
	if limit < 0 {
		return s[max(len(s)+limit, 0):]
	}
	return s[:min(limit, len(s))]
}

// Every reports whether pred holds for every element.
func Every[T any](s []T, pred func(T, int) bool) bool {
	for i, v := range s {
		if !pred(v, i) {
			return false
		}
	}
	return true
}

// Some reports whether pred holds for at least one element.
func Some[T any](s []T, pred func(T, int) bool) bool {
	for i, v := range s {
		if pred(v, i) {
			return true
		}
	}
	return false
}

// Where returns the elements for which pred holds.
func Where[T any](s []T, pred func(T, int) bool) []T {
	out := make([]T, 0, len(s))
	for i, v := range s {
		if pred(v, i) {
			out = append(out, v)
		}
	}
	return out
}

// Reject returns the elements for which pred does not hold.
func Reject[T any](s []T, pred func(T, int) bool) []T {
	return Where(s, func(v T, i int) bool { return !pred(v, i) })
}

// Partition splits s into the elements for which pred holds and the rest.
func Partition[T any](s []T, pred func(T, int) bool) (pass, fail []T) {
	for i, v := range s {
		if pred(v, i) {
			pass = append(pass, v)
		} else {
			fail = append(fail, v)
		}
	}
	return pass, fail
}

// WhereNotNull returns the non-nil elements.
func WhereNotNull(s []any) []any {
	return Where(s, func(v any, _ int) bool { return v != nil })
}

// Map applies fn to every element.
func Map[T, U any](s []T, fn func(T, int) U) []U {
	out := make([]U, len(s))
	for i, v := range s {
		out[i] = fn(v, i)
	}
	return out
}

// MapWithKeys builds a map from the key/value pair fn returns per element.
func MapWithKeys[T any, K comparable, V any](s []T, fn func(T, int) (K, V)) map[K]V {
	out := make(map[K]V, len(s))
	for i, v := range s {
		k, x := fn(v, i)
		out[k] = x
	}
	return out
}

// OnlyValues returns the elements equal to one of values.
func OnlyValues[T comparable](s []T, values ...T) []T {
	return Where(s, func(v T, _ int) bool { return slices.Contains(values, v) })
}

// ExceptValues returns the elements not equal to any of values.
func ExceptValues[T comparable](s []T, values ...T) []T {
	return Where(s, func(v T, _ int) bool { return !slices.Contains(values, v) })
}

// Prepend returns a new slice with v in front of s.
func Prepend[T any](s []T, v T) []T {
	out := make([]T, 0, len(s)+1)
	return append(append(out, v), s...)
}

// Collapse concatenates a slice of slices.
func Collapse[T any](s [][]T) []T {
	return slices.Concat(s...)
}

// CrossJoin returns the cartesian product of the given slices.
func CrossJoin[T any](lists ...[]T) [][]T {
	results := [][]T{{}}
	for _, list := range lists {
		next := make([][]T, 0, len(results)*len(list))
		for _, product := range results {
			for _, item := range list {
				row := make([]T, len(product), len(product)+1)
				copy(row, product)
				next = append(next, append(row, item))
			}
		}
		results = next
	}
	return results
}

// Flatten flattens nested []any lists, and the values of nested maps, up
// to depth levels (a negative depth means no limit).
func Flatten(s []any, depth int) []any {
	out := make([]any, 0, len(s))
	for _, item := range s {
		if !Accessible(item) {
			out = append(out, item)
			continue
		}
		values := containerValues(item)
		if depth != 1 {
			values = Flatten(values, depth-1)
		}
		out = append(out, values...)
	}
	return out
}

func containerValues(c any) []any {
	var out []any
	each(c, func(_ string, v any) { out = append(out, v) })
	return out
}

// Join joins elements with glue, using finalGlue between the last two when
// it is not empty.
func Join(s []string, glue, finalGlue string) string {
	if finalGlue == "" || len(s) < 2 {
		return strings.Join(s, glue)
	}
	return strings.Join(s[:len(s)-1], glue) + finalGlue + s[len(s)-1]
}

// Random returns n distinct elements picked at random, in their original
// order.
func Random[T any](s []T, n int) ([]T, error) {
	if n > len(s) {
		return nil, fmt.Errorf("%w: You requested %d items, but there are only %d items available", ErrNotEnoughItems, n, len(s))
	}
	if n <= 0 {
		return []T{}, nil
	}
	idx := rand.Perm(len(s))[:n]
	slices.Sort(idx)
	out := make([]T, n)
	for i, j := range idx {
		out[i] = s[j]
	}
	return out, nil
}

// RandomOne returns one element picked at random.
func RandomOne[T any](s []T) (T, error) {
	if len(s) == 0 {
		var zero T
		return zero, fmt.Errorf("%w: You requested 1 items, but there are only 0 items available", ErrNotEnoughItems)
	}
	return s[rand.IntN(len(s))], nil
}

// Shuffle returns a shuffled copy of s.
func Shuffle[T any](s []T) []T {
	out := slices.Clone(s)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// Sort returns a sorted copy of s.
func Sort[T cmp.Ordered](s []T) []T {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// SortDesc returns a copy of s sorted in descending order.
func SortDesc[T cmp.Ordered](s []T) []T {
	out := Sort(s)
	slices.Reverse(out)
	return out
}

// SortBy returns a copy of s stably sorted by the key fn extracts.
func SortBy[T any, K cmp.Ordered](s []T, fn func(T) K) []T {
	out := slices.Clone(s)
	slices.SortStableFunc(out, func(a, b T) int { return cmp.Compare(fn(a), fn(b)) })
	return out
}

// SortByDesc is SortBy in descending order.
func SortByDesc[T any, K cmp.Ordered](s []T, fn func(T) K) []T {
	out := slices.Clone(s)
	slices.SortStableFunc(out, func(a, b T) int { return cmp.Compare(fn(b), fn(a)) })
	return out
}
