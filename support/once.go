package support

import (
	"sync"
	"sync/atomic"
)

// Memo memoizes values per key: the first [Memo.Get] for a key computes the
// value and later calls return it. Concurrent calls for one key wait for a
// single computation. The zero value is ready to use and must not be copied
// after first use.
//
// A Memo replaces the source framework's call-site keyed once() helper:
// choose the key explicitly (for example the receiver plus the arguments).
// Computing a key from inside its own computation deadlocks.
type Memo[K comparable, V any] struct {
	mu       sync.Mutex
	entries  map[K]*memoEntry[V]
	disabled atomic.Bool
}

type memoEntry[V any] struct {
	once  sync.Once
	value V
}

// Get returns the memoized value for key, computing it with fn if needed.
func (m *Memo[K, V]) Get(key K, fn func() V) V {
	if m.disabled.Load() {
		return fn()
	}
	m.mu.Lock()
	if m.entries == nil {
		m.entries = map[K]*memoEntry[V]{}
	}
	e, ok := m.entries[key]
	if !ok {
		e = &memoEntry[V]{}
		m.entries[key] = e
	}
	m.mu.Unlock()
	e.once.Do(func() { e.value = fn() })
	return e.value
}

// Forget drops the value for key.
func (m *Memo[K, V]) Forget(key K) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, key)
}

// Flush drops every memoized value.
func (m *Memo[K, V]) Flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = nil
}

// Disable makes Get call fn every time without storing results.
func (m *Memo[K, V]) Disable() { m.disabled.Store(true) }

// Enable turns memoization back on after [Memo.Disable].
func (m *Memo[K, V]) Enable() { m.disabled.Store(false) }
