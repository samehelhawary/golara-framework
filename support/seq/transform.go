package seq

import "iter"

// Map yields fn(v) for every v in s.
func Map[T, U any](s iter.Seq[T], fn func(T) U) iter.Seq[U] {
	return func(yield func(U) bool) {
		for v := range s {
			if !yield(fn(v)) {
				return
			}
		}
	}
}

// MapErr yields fn(v) and its error for every v in s. It stops after the
// first pair whose error is not nil.
func MapErr[T, U any](s iter.Seq[T], fn func(T) (U, error)) iter.Seq2[U, error] {
	return func(yield func(U, error) bool) {
		for v := range s {
			u, err := fn(v)
			if !yield(u, err) || err != nil {
				return
			}
		}
	}
}

// Filter yields the items of s for which keep returns true.
func Filter[T any](s iter.Seq[T], keep func(T) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		for v := range s {
			if keep(v) && !yield(v) {
				return
			}
		}
	}
}

// Reject yields the items of s for which drop returns false.
func Reject[T any](s iter.Seq[T], drop func(T) bool) iter.Seq[T] {
	return Filter(s, func(v T) bool { return !drop(v) })
}

// FlatMap yields the elements of fn(v) for every v in s.
func FlatMap[T, U any](s iter.Seq[T], fn func(T) []U) iter.Seq[U] {
	return func(yield func(U) bool) {
		for v := range s {
			for _, u := range fn(v) {
				if !yield(u) {
					return
				}
			}
		}
	}
}

// Collapse flattens a sequence of slices into a sequence of their elements.
func Collapse[T any](s iter.Seq[[]T]) iter.Seq[T] {
	return FlatMap(s, func(v []T) []T { return v })
}

// Concat yields the items of each sequence in turn, the equivalent of the
// source's concat() and merge() for lists.
func Concat[T any](seqs ...iter.Seq[T]) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, s := range seqs {
			for v := range s {
				if !yield(v) {
					return
				}
			}
		}
	}
}

// Multiply yields the whole of s n times, running s again for each pass.
func Multiply[T any](s iter.Seq[T], n int) iter.Seq[T] {
	return func(yield func(T) bool) {
		for range n {
			for v := range s {
				if !yield(v) {
					return
				}
			}
		}
	}
}

// Take yields the first n items of s. It does not pull item n+1.
func Take[T any](s iter.Seq[T], n int) iter.Seq[T] {
	return func(yield func(T) bool) {
		if n <= 0 {
			return
		}
		i := 0
		for v := range s {
			if !yield(v) {
				return
			}
			if i++; i == n {
				return
			}
		}
	}
}

// TakeWhile yields items while pred returns true, and stops at the first
// item for which it returns false. That item is pulled but not yielded.
func TakeWhile[T any](s iter.Seq[T], pred func(T) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		for v := range s {
			if !pred(v) || !yield(v) {
				return
			}
		}
	}
}

// TakeUntil yields items until pred returns true. The matching item is
// pulled but not yielded.
func TakeUntil[T any](s iter.Seq[T], pred func(T) bool) iter.Seq[T] {
	return TakeWhile(s, func(v T) bool { return !pred(v) })
}

// Skip yields the items of s after the first n.
func Skip[T any](s iter.Seq[T], n int) iter.Seq[T] {
	return func(yield func(T) bool) {
		i := 0
		for v := range s {
			if i < n {
				i++
				continue
			}
			if !yield(v) {
				return
			}
		}
	}
}

// SkipWhile skips items while pred returns true, then yields the rest.
func SkipWhile[T any](s iter.Seq[T], pred func(T) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		skipping := true
		for v := range s {
			if skipping && pred(v) {
				continue
			}
			skipping = false
			if !yield(v) {
				return
			}
		}
	}
}

// SkipUntil skips items until pred returns true, then yields that item and
// the rest.
func SkipUntil[T any](s iter.Seq[T], pred func(T) bool) iter.Seq[T] {
	return SkipWhile(s, func(v T) bool { return !pred(v) })
}

// Slice yields up to length items starting at offset. A negative length
// means no limit. A negative offset counts from the end, which needs the
// whole sequence: s is then read into memory when iteration starts.
func Slice[T any](s iter.Seq[T], offset, length int) iter.Seq[T] {
	if offset < 0 {
		return func(yield func(T) bool) {
			all := Collect(s)
			start := max(len(all)+offset, 0)
			end := len(all)
			if length >= 0 {
				end = min(start+length, len(all))
			}
			for _, v := range all[start:end] {
				if !yield(v) {
					return
				}
			}
		}
	}
	s = Skip(s, offset)
	if length >= 0 {
		s = Take(s, length)
	}
	return s
}

// ForPage yields the items on the given 1-based page.
func ForPage[T any](s iter.Seq[T], page, perPage int) iter.Seq[T] {
	return Slice(s, max(page-1, 0)*perPage, perPage)
}

// Nth yields every step-th item, starting at offset. It panics when step is
// less than 1, as the source throws.
func Nth[T any](s iter.Seq[T], step, offset int) iter.Seq[T] {
	if step < 1 {
		panic("seq: Nth step must be at least 1")
	}
	return func(yield func(T) bool) {
		pos := 0
		for v := range Skip(s, offset) {
			if pos%step == 0 && !yield(v) {
				return
			}
			pos++
		}
	}
}

// Pad yields the items of s, then v until size items have been yielded.
// A negative size pads at the front to -size items, which needs the whole
// sequence: s is then read into memory when iteration starts.
func Pad[T any](s iter.Seq[T], size int, v T) iter.Seq[T] {
	if size < 0 {
		return func(yield func(T) bool) {
			all := Collect(s)
			for range -size - len(all) {
				if !yield(v) {
					return
				}
			}
			for _, item := range all {
				if !yield(item) {
					return
				}
			}
		}
	}
	return func(yield func(T) bool) {
		n := 0
		for item := range s {
			if !yield(item) {
				return
			}
			n++
		}
		for ; n < size; n++ {
			if !yield(v) {
				return
			}
		}
	}
}

// Unique yields each distinct item once, in first-seen order. Each
// iteration starts with an empty set.
func Unique[T comparable](s iter.Seq[T]) iter.Seq[T] {
	return UniqueBy(s, func(v T) T { return v })
}

// UniqueBy yields the first item for each distinct key(item).
func UniqueBy[T any, K comparable](s iter.Seq[T], key func(T) K) iter.Seq[T] {
	return func(yield func(T) bool) {
		seen := map[K]struct{}{}
		for v := range s {
			k := key(v)
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			if !yield(v) {
				return
			}
		}
	}
}

// TapEach calls fn for each item as it passes through, without changing it.
func TapEach[T any](s iter.Seq[T], fn func(T)) iter.Seq[T] {
	return func(yield func(T) bool) {
		for v := range s {
			fn(v)
			if !yield(v) {
				return
			}
		}
	}
}

// Zip pairs the items of a and b. It stops when either runs out; unlike the
// source, it does not pad the shorter side with null.
func Zip[A, B any](a iter.Seq[A], b iter.Seq[B]) iter.Seq2[A, B] {
	return func(yield func(A, B) bool) {
		next, stop := iter.Pull(b)
		defer stop()
		for va := range a {
			vb, ok := next()
			if !ok || !yield(va, vb) {
				return
			}
		}
	}
}
