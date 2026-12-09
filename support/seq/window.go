package seq

import "iter"

// Chunk yields consecutive slices of up to size items. Each slice is newly
// allocated, so callers may keep it. A size of 0 or less yields nothing.
func Chunk[T any](s iter.Seq[T], size int) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		if size <= 0 {
			return
		}
		chunk := make([]T, 0, size)
		for v := range s {
			chunk = append(chunk, v)
			if len(chunk) == size {
				if !yield(chunk) {
					return
				}
				chunk = make([]T, 0, size)
			}
		}
		if len(chunk) > 0 {
			yield(chunk)
		}
	}
}

// ChunkWhile groups consecutive items: an item joins the current chunk while
// same(item, chunk) returns true, and starts a new chunk otherwise. chunk is
// never empty when same is called.
func ChunkWhile[T any](s iter.Seq[T], same func(item T, chunk []T) bool) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		var chunk []T
		for v := range s {
			if len(chunk) > 0 && !same(v, chunk) {
				if !yield(chunk) {
					return
				}
				chunk = nil
			}
			chunk = append(chunk, v)
		}
		if len(chunk) > 0 {
			yield(chunk)
		}
	}
}

// Sliding yields windows of size items, moving step items each time. Each
// window is newly allocated. It panics when size or step is less than 1, as
// the source throws.
func Sliding[T any](s iter.Seq[T], size, step int) iter.Seq[[]T] {
	if size < 1 {
		panic("seq: Sliding size must be at least 1")
	}
	if step < 1 {
		panic("seq: Sliding step must be at least 1")
	}
	return func(yield func([]T) bool) {
		window := make([]T, 0, size)
		skip := 0
		for v := range s {
			if skip > 0 {
				skip--
				continue
			}
			window = append(window, v)
			if len(window) < size {
				continue
			}
			if !yield(window) {
				return
			}
			next := make([]T, 0, size)
			if step < size {
				next = append(next, window[step:]...)
			}
			window = next
			skip = max(step-size, 0)
		}
	}
}
