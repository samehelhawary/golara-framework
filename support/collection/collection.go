package collection

import (
	"encoding/json"
	"iter"
	"slices"
)

// Collection is a fluent, generic list. See the package documentation.
type Collection[T any] struct {
	items []T
}

// New returns a collection of the given items. The items are copied.
func New[T any](items ...T) Collection[T] {
	return Collection[T]{items: slices.Clone(items)}
}

// From returns a collection over a copy of items.
func From[T any](items []T) Collection[T] {
	return Collection[T]{items: slices.Clone(items)}
}

// Wrap returns a collection that uses items directly, without copying. The
// caller must not modify items afterwards. Use it to avoid a copy on hot
// paths.
func Wrap[T any](items []T) Collection[T] {
	return Collection[T]{items: items}
}

// Collect returns a collection of the values produced by seq.
func Collect[T any](seq iter.Seq[T]) Collection[T] {
	return Collection[T]{items: slices.Collect(seq)}
}

// Empty returns an empty collection.
func Empty[T any]() Collection[T] { return Collection[T]{} }

// Times returns a collection of n items produced by fn, which receives the
// numbers 1..n, as in the source framework.
func Times[T any](n int, fn func(i int) T) Collection[T] {
	if n < 1 {
		return Collection[T]{}
	}
	items := make([]T, n)
	for i := range items {
		items[i] = fn(i + 1)
	}
	return Collection[T]{items: items}
}

// Range returns the integers from start to end, inclusive. It counts down
// when start > end. The step defaults to 1; its sign is ignored.
func Range(start, end int, step ...int) Collection[int] {
	s := 1
	if len(step) > 0 && step[0] != 0 {
		s = step[0]
		if s < 0 {
			s = -s
		}
	}
	if start <= end {
		items := make([]int, 0, (end-start)/s+1)
		for i := start; i <= end; i += s {
			items = append(items, i)
		}
		return Collection[int]{items: items}
	}
	items := make([]int, 0, (start-end)/s+1)
	for i := start; i >= end; i -= s {
		items = append(items, i)
	}
	return Collection[int]{items: items}
}

// FromJSON decodes a JSON array into a collection.
func FromJSON[T any](data []byte) (Collection[T], error) {
	var c Collection[T]
	err := json.Unmarshal(data, &c)
	return c, err
}

// All returns an iterator over the items.
func (c Collection[T]) All() iter.Seq[T] { return slices.Values(c.items) }

// Indexed returns an iterator over index/item pairs.
func (c Collection[T]) Indexed() iter.Seq2[int, T] { return slices.All(c.items) }

// ToSlice returns a copy of the items.
func (c Collection[T]) ToSlice() []T { return slices.Clone(c.items) }

// Unwrap returns the underlying slice without copying. Do not modify it.
func (c Collection[T]) Unwrap() []T { return c.items }

// Clone returns a copy of the collection.
func (c Collection[T]) Clone() Collection[T] { return Collection[T]{items: slices.Clone(c.items)} }

// Values returns a copy of the collection. A Collection is always a list, so
// this only exists for parity with the source framework.
func (c Collection[T]) Values() Collection[T] { return c.Clone() }

// Keys returns the indexes 0..n-1.
func (c Collection[T]) Keys() Collection[int] {
	keys := make([]int, len(c.items))
	for i := range keys {
		keys[i] = i
	}
	return Collection[int]{items: keys}
}

// Count returns the number of items.
func (c Collection[T]) Count() int { return len(c.items) }

// IsEmpty reports whether the collection has no items.
func (c Collection[T]) IsEmpty() bool { return len(c.items) == 0 }

// IsNotEmpty reports whether the collection has items.
func (c Collection[T]) IsNotEmpty() bool { return len(c.items) > 0 }

// Get returns the item at index i. A negative i counts from the end.
func (c Collection[T]) Get(i int) (T, bool) {
	if i < 0 {
		i += len(c.items)
	}
	if i < 0 || i >= len(c.items) {
		var zero T
		return zero, false
	}
	return c.items[i], true
}

// GetOr returns the item at index i, or def when there is none.
func (c Collection[T]) GetOr(i int, def T) T {
	if v, ok := c.Get(i); ok {
		return v
	}
	return def
}

// Has reports whether every index exists.
func (c Collection[T]) Has(indexes ...int) bool {
	if len(indexes) == 0 {
		return false
	}
	for _, i := range indexes {
		if i < 0 || i >= len(c.items) {
			return false
		}
	}
	return true
}

// HasAny reports whether at least one index exists.
func (c Collection[T]) HasAny(indexes ...int) bool {
	for _, i := range indexes {
		if i >= 0 && i < len(c.items) {
			return true
		}
	}
	return false
}

// MarshalJSON encodes the collection as a JSON array. An empty collection
// encodes as [], never null.
func (c Collection[T]) MarshalJSON() ([]byte, error) {
	if c.items == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(c.items)
}

// UnmarshalJSON decodes a JSON array into the collection. JSON null gives an
// empty collection.
func (c *Collection[T]) UnmarshalJSON(data []byte) error {
	var items []T
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	c.items = items
	return nil
}

// ToJSON encodes the collection as JSON.
func (c Collection[T]) ToJSON() (string, error) {
	b, err := c.MarshalJSON()
	return string(b), err
}

// ToPrettyJSON encodes the collection as indented JSON.
func (c Collection[T]) ToPrettyJSON() (string, error) {
	items := c.items
	if items == nil {
		items = []T{}
	}
	b, err := json.MarshalIndent(items, "", "    ")
	return string(b), err
}
