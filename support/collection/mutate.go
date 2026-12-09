package collection

import (
	"slices"
	"strconv"
)

func itoa(i int) string { return strconv.Itoa(i) }

// Push appends items to the collection in place.
func (c *Collection[T]) Push(items ...T) *Collection[T] {
	c.items = append(c.items, items...)
	return c
}

// Add appends one item in place.
func (c *Collection[T]) Add(item T) *Collection[T] { return c.Push(item) }

// Prepend inserts items at the start of the collection in place.
func (c *Collection[T]) Prepend(items ...T) *Collection[T] {
	c.items = slices.Insert(c.items, 0, items...)
	return c
}

// Unshift is an alias of Prepend.
func (c *Collection[T]) Unshift(items ...T) *Collection[T] { return c.Prepend(items...) }

// Pop removes and returns the last item.
func (c *Collection[T]) Pop() (T, bool) {
	n := len(c.items)
	if n == 0 {
		var zero T
		return zero, false
	}
	v := c.items[n-1]
	var zero T
	c.items[n-1] = zero
	c.items = c.items[:n-1]
	return v, true
}

// PopN removes the last n items and returns them, last item first.
func (c *Collection[T]) PopN(n int) Collection[T] {
	n = min(max(n, 0), len(c.items))
	out := make([]T, n)
	for i := range n {
		out[i], _ = c.Pop()
	}
	return Collection[T]{items: out}
}

// Shift removes and returns the first item.
func (c *Collection[T]) Shift() (T, bool) {
	if len(c.items) == 0 {
		var zero T
		return zero, false
	}
	v := c.items[0]
	c.items = slices.Delete(c.items, 0, 1)
	return v, true
}

// ShiftN removes the first n items and returns them in order.
func (c *Collection[T]) ShiftN(n int) Collection[T] {
	n = min(max(n, 0), len(c.items))
	out := slices.Clone(c.items[:n])
	c.items = slices.Delete(c.items, 0, n)
	return Collection[T]{items: out}
}

// Put sets the item at index i in place. An index at or past the end
// appends the item.
func (c *Collection[T]) Put(i int, v T) *Collection[T] {
	if i >= 0 && i < len(c.items) {
		c.items[i] = v
	} else {
		c.items = append(c.items, v)
	}
	return c
}

// Forget removes the items at the given indexes in place.
func (c *Collection[T]) Forget(indexes ...int) *Collection[T] {
	*c = c.Except(indexes...)
	return c
}

// Pull removes the item at index i and returns it.
func (c *Collection[T]) Pull(i int) (T, bool) {
	v, ok := c.Get(i)
	if !ok {
		return v, false
	}
	if i < 0 {
		i += len(c.items)
	}
	c.items = slices.Delete(c.items, i, i+1)
	return v, true
}

// Splice removes length items starting at offset, inserts replacement in
// their place, and returns the removed items. Offset and length follow PHP's
// array_splice: negative values count from the end. To remove everything
// from offset, pass c.Count() as length.
func (c *Collection[T]) Splice(offset, length int, replacement ...T) Collection[T] {
	start, end := sliceBounds(len(c.items), offset, length)
	removed := slices.Clone(c.items[start:end])
	c.items = slices.Replace(c.items, start, end, replacement...)
	return Collection[T]{items: removed}
}

// Transform replaces each item with the result of fn, in place.
func (c *Collection[T]) Transform(fn func(T) T) *Collection[T] {
	for i, v := range c.items {
		c.items[i] = fn(v)
	}
	return c
}
