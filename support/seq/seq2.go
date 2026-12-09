package seq

import "iter"

// Enumerate pairs each item with its 0-based index.
func Enumerate[T any](s iter.Seq[T]) iter.Seq2[int, T] {
	return func(yield func(int, T) bool) {
		i := 0
		for v := range s {
			if !yield(i, v) {
				return
			}
			i++
		}
	}
}

// Keys yields the keys of s.
func Keys[K, V any](s iter.Seq2[K, V]) iter.Seq[K] {
	return func(yield func(K) bool) {
		for k := range s {
			if !yield(k) {
				return
			}
		}
	}
}

// Values yields the values of s.
func Values[K, V any](s iter.Seq2[K, V]) iter.Seq[V] {
	return func(yield func(V) bool) {
		for _, v := range s {
			if !yield(v) {
				return
			}
		}
	}
}

// Flip swaps the keys and values of s.
func Flip[K, V any](s iter.Seq2[K, V]) iter.Seq2[V, K] {
	return func(yield func(V, K) bool) {
		for k, v := range s {
			if !yield(v, k) {
				return
			}
		}
	}
}

// KeyBy pairs each item with key(item).
func KeyBy[T any, K any](s iter.Seq[T], key func(T) K) iter.Seq2[K, T] {
	return func(yield func(K, T) bool) {
		for v := range s {
			if !yield(key(v), v) {
				return
			}
		}
	}
}

// MapWithKeys turns each item into a key/value pair.
func MapWithKeys[T, K, V any](s iter.Seq[T], fn func(T) (K, V)) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		for v := range s {
			if !yield(fn(v)) {
				return
			}
		}
	}
}

// HasKey reports whether s has the key k. It stops at the first match.
func HasKey[K comparable, V any](s iter.Seq2[K, V], k K) bool {
	for key := range s {
		if key == k {
			return true
		}
	}
	return false
}

// HasAnyKey reports whether s has any of the given keys.
func HasAnyKey[K comparable, V any](s iter.Seq2[K, V], keys ...K) bool {
	want := make(map[K]struct{}, len(keys))
	for _, k := range keys {
		want[k] = struct{}{}
	}
	for key := range s {
		if _, ok := want[key]; ok {
			return true
		}
	}
	return false
}

// Get returns the value for the first occurrence of key k.
func Get[K comparable, V any](s iter.Seq2[K, V], k K) (V, bool) {
	for key, v := range s {
		if key == k {
			return v, true
		}
	}
	var zero V
	return zero, false
}
