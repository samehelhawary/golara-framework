package cache

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Memory is an in-process store with in-process locks: the source
// framework's array store. Values and locks live until they expire or the
// process ends; it is safe for concurrent use.
type Memory struct {
	mu     sync.Mutex
	values map[string]memoryEntry
	locks  map[string]memoryLock
}

type memoryEntry struct {
	value   []byte
	expires time.Time // zero: no expiry
}

type memoryLock struct {
	owner   string
	expires time.Time // zero: no expiry
}

var _ LockStore = (*Memory)(nil)

// NewMemory returns an empty memory store.
func NewMemory() *Memory {
	return &Memory{values: map[string]memoryEntry{}, locks: map[string]memoryLock{}}
}

func expiry(ctx context.Context, ttl time.Duration) time.Time {
	if ttl <= 0 {
		return time.Time{}
	}
	return chrono.Now(ctx).Add(ttl)
}

func live(ctx context.Context, expires time.Time) bool {
	return expires.IsZero() || chrono.Now(ctx).Before(expires)
}

func (m *Memory) entry(ctx context.Context, key string) (memoryEntry, bool) {
	e, ok := m.values[key]
	if ok && !live(ctx, e.expires) {
		delete(m.values, key)
		return memoryEntry{}, false
	}
	return e, ok
}

// Get returns the value at key.
func (m *Memory) Get(ctx context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entry(ctx, key)
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), e.value...), true, nil
}

// Put stores value at key.
func (m *Memory) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key] = memoryEntry{value: append([]byte(nil), value...), expires: expiry(ctx, ttl)}
	return nil
}

// Add stores value at key when it is missing.
func (m *Memory) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.entry(ctx, key); ok {
		return false, nil
	}
	m.values[key] = memoryEntry{value: append([]byte(nil), value...), expires: expiry(ctx, ttl)}
	return true, nil
}

// Forget removes key.
func (m *Memory) Forget(ctx context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.entry(ctx, key)
	delete(m.values, key)
	return ok, nil
}

// Increment adds by to the integer at key.
func (m *Memory) Increment(ctx context.Context, key string, by int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entry(ctx, key)
	var n int64
	if ok {
		var err error
		if n, err = strconv.ParseInt(string(e.value), 10, 64); err != nil {
			return 0, ErrNotInteger
		}
	}
	n += by
	e.value = []byte(strconv.FormatInt(n, 10))
	m.values[key] = e
	return n, nil
}

// Flush removes every value and lock.
func (m *Memory) Flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.values)
	clear(m.locks)
}

// Lock returns a lock on name.
func (m *Memory) Lock(name string, ttl time.Duration, owner ...string) Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return NewLock(memoryLocks{m}, name, ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (m *Memory) RestoreLock(name, owner string) Lock { return m.Lock(name, 0, owner) }

// memoryLocks is the ArrayLock driver.
type memoryLocks struct{ m *Memory }

func (d memoryLocks) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	d.m.mu.Lock()
	defer d.m.mu.Unlock()
	if l, ok := d.m.locks[name]; ok && live(ctx, l.expires) {
		return false, nil
	}
	d.m.locks[name] = memoryLock{owner: owner, expires: expiry(ctx, ttl)}
	return true, nil
}

func (d memoryLocks) current(ctx context.Context, name string) (memoryLock, bool) {
	l, ok := d.m.locks[name]
	if ok && !live(ctx, l.expires) {
		return memoryLock{}, false
	}
	return l, ok
}

func (d memoryLocks) Release(ctx context.Context, name, owner string) (bool, error) {
	d.m.mu.Lock()
	defer d.m.mu.Unlock()
	l, ok := d.current(ctx, name)
	if !ok || l.owner != owner {
		return false, nil
	}
	delete(d.m.locks, name)
	return true, nil
}

func (d memoryLocks) ForceRelease(_ context.Context, name string) error {
	d.m.mu.Lock()
	defer d.m.mu.Unlock()
	delete(d.m.locks, name)
	return nil
}

func (d memoryLocks) CurrentOwner(ctx context.Context, name string) (string, bool, error) {
	d.m.mu.Lock()
	defer d.m.mu.Unlock()
	l, ok := d.current(ctx, name)
	return l.owner, ok, nil
}

func (d memoryLocks) Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	d.m.mu.Lock()
	defer d.m.mu.Unlock()
	l, ok := d.current(ctx, name)
	if !ok || l.owner != owner {
		return false, nil
	}
	l.expires = expiry(ctx, ttl)
	d.m.locks[name] = l
	return true, nil
}
