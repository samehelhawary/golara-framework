package seq

import (
	"bufio"
	"io"
	"iter"
)

// Integer is the set of integer types accepted by [Range].
type Integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// Number is the set of numeric types accepted by [Sum] and [Avg].
type Number interface {
	Integer | ~float32 | ~float64
}

// Empty returns a sequence with no items.
func Empty[T any]() iter.Seq[T] {
	return func(func(T) bool) {}
}

// Of returns a sequence of the given items.
func Of[T any](items ...T) iter.Seq[T] {
	return FromSlice(items)
}

// FromSlice returns a sequence over the elements of s. The slice is read
// lazily, on each iteration.
func FromSlice[T any](s []T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, v := range s {
			if !yield(v) {
				return
			}
		}
	}
}

// Range returns the integers from start to end, both inclusive. It counts
// down when start is greater than end.
func Range[T Integer](start, end T) iter.Seq[T] {
	return func(yield func(T) bool) {
		if start <= end {
			for i := start; ; i++ {
				if !yield(i) || i == end {
					return
				}
			}
		}
		for i := start; ; i-- {
			if !yield(i) || i == end {
				return
			}
		}
	}
}

// Times returns fn(1), fn(2), …, fn(n). With a nil fn it returns 1…n as
// produced by fn; use [TimesInt] for the plain numbers. A negative n yields
// forever, like the source's times(INF).
func Times[T any](n int, fn func(i int) T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for i := 1; n < 0 || i <= n; i++ {
			if !yield(fn(i)) {
				return
			}
		}
	}
}

// TimesInt returns 1, 2, …, n. A negative n yields forever.
func TimesInt(n int) iter.Seq[int] {
	return Times(n, func(i int) int { return i })
}

// Generate returns the infinite sequence fn(), fn(), …. Bound it with
// [Take], [TakeWhile] or a break.
func Generate[T any](fn func() T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for yield(fn()) {
		}
	}
}

// Repeat yields v n times, or forever when n is negative.
func Repeat[T any](v T, n int) iter.Seq[T] {
	return func(yield func(T) bool) {
		for i := 0; n < 0 || i < n; i++ {
			if !yield(v) {
				return
			}
		}
	}
}

// MaxLineSize is the longest line [Lines] accepts.
const MaxLineSize = 16 << 20

// Lines yields the lines of r without their line endings (\n or \r\n). If
// reading fails, the last pair carries the error and an empty line. Lines up
// to [MaxLineSize] bytes are accepted.
func Lines(r io.Reader) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64<<10), MaxLineSize)
		for sc.Scan() {
			if !yield(sc.Text(), nil) {
				return
			}
		}
		if err := sc.Err(); err != nil {
			yield("", err)
		}
	}
}

// Eager reads s once into memory and returns a sequence over the result,
// the equivalent of the source's eager().
func Eager[T any](s iter.Seq[T]) iter.Seq[T] {
	return FromSlice(Collect(s))
}
