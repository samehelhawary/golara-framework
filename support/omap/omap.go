package omap

import (
	"iter"
)

type entry[K comparable, V any] struct {
	key   K
	value V
	live  bool
}

// Map is an insertion-ordered map. The zero value is ready to use.
type Map[K comparable, V any] struct {
	entries []entry[K, V]
	index   map[K]int
	dead    int
}

// New returns an empty map with room for capacity entries.
func New[K comparable, V any](capacity int) *Map[K, V] {
	return &Map[K, V]{
		entries: make([]entry[K, V], 0, capacity),
		index:   make(map[K]int, capacity),
	}
}

// Pair is a key/value pair used to build a Map with Of.
type Pair[K comparable, V any] struct {
	Key   K
	Value V
}

// P builds a Pair.
func P[K comparable, V any](key K, value V) Pair[K, V] {
	return Pair[K, V]{Key: key, Value: value}
}

// Of builds a map from pairs, in order. A repeated key keeps its first
// position and its last value.
func Of[K comparable, V any](pairs ...Pair[K, V]) *Map[K, V] {
	m := New[K, V](len(pairs))
	for _, p := range pairs {
		m.Set(p.Key, p.Value)
	}
	return m
}

// Len returns the number of live entries.
func (m *Map[K, V]) Len() int {
	if m == nil {
		return 0
	}
	return len(m.entries) - m.dead
}

// Set stores value under key. An existing key keeps its position.
func (m *Map[K, V]) Set(key K, value V) {
	if m.index == nil {
		m.index = make(map[K]int)
	}
	if i, ok := m.index[key]; ok {
		m.entries[i].value = value
		return
	}
	m.index[key] = len(m.entries)
	m.entries = append(m.entries, entry[K, V]{key: key, value: value, live: true})
}

// Get returns the value stored under key and whether it was present.
func (m *Map[K, V]) Get(key K) (V, bool) {
	if m != nil {
		if i, ok := m.index[key]; ok {
			return m.entries[i].value, true
		}
	}
	var zero V
	return zero, false
}

// GetOr returns the value stored under key, or def when key is absent.
func (m *Map[K, V]) GetOr(key K, def V) V {
	if v, ok := m.Get(key); ok {
		return v
	}
	return def
}

// Has reports whether key is present.
func (m *Map[K, V]) Has(key K) bool {
	if m == nil {
		return false
	}
	_, ok := m.index[key]
	return ok
}

// Delete removes key and reports whether it was present.
func (m *Map[K, V]) Delete(key K) bool {
	if m == nil {
		return false
	}
	i, ok := m.index[key]
	if !ok {
		return false
	}
	delete(m.index, key)
	var zero entry[K, V]
	m.entries[i] = zero
	m.dead++
	if m.dead > 16 && m.dead > len(m.entries)/2 {
		m.compact()
	}
	return true
}

func (m *Map[K, V]) compact() {
	live := m.entries[:0]
	for _, e := range m.entries {
		if e.live {
			m.index[e.key] = len(live)
			live = append(live, e)
		}
	}
	clear(m.entries[len(live):])
	m.entries = live
	m.dead = 0
}

// Clear removes every entry, keeping allocated storage.
func (m *Map[K, V]) Clear() {
	clear(m.entries)
	m.entries = m.entries[:0]
	clear(m.index)
	m.dead = 0
}

// All iterates over the entries in insertion order. The map must not be
// modified during iteration, except through Set on an existing key.
func (m *Map[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil {
			return
		}
		for i := range m.entries {
			e := &m.entries[i]
			if e.live && !yield(e.key, e.value) {
				return
			}
		}
	}
}

// Keys returns the keys in insertion order.
func (m *Map[K, V]) Keys() []K {
	out := make([]K, 0, m.Len())
	for k := range m.All() {
		out = append(out, k)
	}
	return out
}

// Values returns the values in insertion order.
func (m *Map[K, V]) Values() []V {
	out := make([]V, 0, m.Len())
	for _, v := range m.All() {
		out = append(out, v)
	}
	return out
}

// First returns the oldest entry. ok is false when the map is empty.
func (m *Map[K, V]) First() (key K, value V, ok bool) {
	if m != nil {
		for i := range m.entries {
			if e := &m.entries[i]; e.live {
				return e.key, e.value, true
			}
		}
	}
	return key, value, false
}

// Last returns the newest entry. ok is false when the map is empty.
func (m *Map[K, V]) Last() (key K, value V, ok bool) {
	if m != nil {
		for i := len(m.entries) - 1; i >= 0; i-- {
			if e := &m.entries[i]; e.live {
				return e.key, e.value, true
			}
		}
	}
	return key, value, false
}

// Clone returns a shallow copy with tombstones removed.
func (m *Map[K, V]) Clone() *Map[K, V] {
	out := New[K, V](m.Len())
	for k, v := range m.All() {
		out.index[k] = len(out.entries)
		out.entries = append(out.entries, entry[K, V]{key: k, value: v, live: true})
	}
	return out
}

// ToMap returns the entries as a plain, unordered Go map.
func (m *Map[K, V]) ToMap() map[K]V {
	out := make(map[K]V, m.Len())
	for k, v := range m.All() {
		out[k] = v
	}
	return out
}
