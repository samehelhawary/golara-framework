package cache

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// DefaultMemoryMaxBytes bounds a memory store built without a size: 64
// MiB of keys and values.
const DefaultMemoryMaxBytes = 64 << 20

// memoryShards is the number of independently locked shards; a power of
// two.
const memoryShards = 16

// entryOverhead is the bookkeeping counted for each entry on top of its
// key and value: the entry struct, its map slot and list links.
const entryOverhead = 96

// MemoryOptions configure a memory store.
type MemoryOptions struct {
	// MaxBytes bounds the keys and values held (plus a small overhead per
	// entry); the least recently used entries are evicted past it.
	// DefaultMemoryMaxBytes when 0 or less.
	MaxBytes int64
}

// Memory is an in-process store with in-process locks: the source
// framework's array store, bounded in size. Values live in 16 shards, each
// an LRU list under its own mutex, so concurrent keys rarely contend; past
// MaxBytes the least recently used entries of a shard are evicted (the
// source ArrayStore is unbounded). Values are copied in and out. Locks
// are never evicted. It is safe for concurrent use.
type Memory struct {
	shards [memoryShards]memoryShard

	lmu   sync.Mutex
	locks map[string]memoryLock
}

type memoryShard struct {
	mu       sync.Mutex
	items    map[string]*memoryEntry
	head     memoryEntry // sentinel: head.next is the most recently used
	used     int64
	maxBytes int64
}

type memoryEntry struct {
	key        string
	value      []byte
	expires    time.Time // zero: no expiry
	prev, next *memoryEntry
}

type memoryLock struct {
	owner   string
	expires time.Time // zero: no expiry
}

var (
	_ LockStore   = (*Memory)(nil)
	_ LockFlusher = (*Memory)(nil)
	_ TagStore    = (*Memory)(nil)
)

// NewMemory returns an empty memory store of DefaultMemoryMaxBytes.
func NewMemory() *Memory { return NewMemoryWith(MemoryOptions{}) }

// NewMemoryWith returns an empty memory store with opts.
func NewMemoryWith(opts MemoryOptions) *Memory {
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = DefaultMemoryMaxBytes
	}
	m := &Memory{locks: map[string]memoryLock{}}
	per := max(opts.MaxBytes/memoryShards, 1)
	for i := range m.shards {
		s := &m.shards[i]
		s.items = map[string]*memoryEntry{}
		s.head.prev, s.head.next = &s.head, &s.head
		s.maxBytes = per
	}
	return m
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

// shard picks the shard of key with FNV-1a.
func (m *Memory) shard(key string) *memoryShard {
	h := uint32(2166136261)
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return &m.shards[h&(memoryShards-1)]
}

func entrySize(key string, value []byte) int64 {
	return int64(len(key) + len(value) + entryOverhead)
}

func (s *memoryShard) unlink(e *memoryEntry) {
	e.prev.next, e.next.prev = e.next, e.prev
	e.prev, e.next = nil, nil
}

func (s *memoryShard) pushFront(e *memoryEntry) {
	e.prev, e.next = &s.head, s.head.next
	s.head.next.prev = e
	s.head.next = e
}

func (s *memoryShard) remove(e *memoryEntry) {
	s.unlink(e)
	delete(s.items, e.key)
	s.used -= entrySize(e.key, e.value)
}

// entry returns the live entry at key, dropping an expired one.
func (s *memoryShard) entry(ctx context.Context, key string) *memoryEntry {
	e := s.items[key]
	if e == nil {
		return nil
	}
	if !live(ctx, e.expires) {
		s.remove(e)
		return nil
	}
	return e
}

// set stores value (owned by the shard) at key and evicts the least
// recently used entries past the bound.
func (s *memoryShard) set(key string, value []byte, expires time.Time) {
	if e := s.items[key]; e != nil {
		s.used += int64(len(value) - len(e.value))
		e.value, e.expires = value, expires
		s.unlink(e)
		s.pushFront(e)
	} else {
		e = &memoryEntry{key: key, value: value, expires: expires}
		s.items[key] = e
		s.used += entrySize(key, value)
		s.pushFront(e)
	}
	for s.used > s.maxBytes && s.head.prev != s.head.next {
		s.remove(s.head.prev)
	}
}

// Get returns a copy of the value at key.
func (m *Memory) Get(ctx context.Context, key string) ([]byte, bool, error) {
	s := m.shard(key)
	s.mu.Lock()
	e := s.entry(ctx, key)
	if e == nil {
		s.mu.Unlock()
		return nil, false, nil
	}
	s.unlink(e)
	s.pushFront(e)
	v := append([]byte(nil), e.value...)
	s.mu.Unlock()
	return v, true, nil
}

// Many returns copies of the values at keys.
func (m *Memory) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	return manyEach(ctx, m, keys)
}

// Put stores a copy of value at key.
func (m *Memory) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	v := append([]byte(nil), value...)
	exp := expiry(ctx, ttl)
	s := m.shard(key)
	s.mu.Lock()
	s.set(key, v, exp)
	s.mu.Unlock()
	return nil
}

// PutMany stores copies of values.
func (m *Memory) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	return putManyEach(ctx, m, values, ttl)
}

// Forever stores a copy of value at key without expiry.
func (m *Memory) Forever(ctx context.Context, key string, value []byte) error {
	return m.Put(ctx, key, value, 0)
}

// Add stores value at key when it is missing.
func (m *Memory) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	s := m.shard(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entry(ctx, key) != nil {
		return false, nil
	}
	s.set(key, append([]byte(nil), value...), expiry(ctx, ttl))
	return true, nil
}

// Forget removes key.
func (m *Memory) Forget(ctx context.Context, key string) (bool, error) {
	s := m.shard(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entry(ctx, key)
	if e == nil {
		return false, nil
	}
	s.remove(e)
	return true, nil
}

// Increment adds by to the integer at key.
func (m *Memory) Increment(ctx context.Context, key string, by int64) (int64, error) {
	s := m.shard(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	var (
		n   int64
		exp time.Time
	)
	if e := s.entry(ctx, key); e != nil {
		var ok bool
		if n, ok = parseCounter(e.value); !ok {
			return 0, ErrNotInteger
		}
		exp = e.expires
	}
	n += by
	s.set(key, strconv.AppendInt(nil, n, 10), exp)
	return n, nil
}

// Decrement subtracts by from the integer at key.
func (m *Memory) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	return m.Increment(ctx, key, -by)
}

// Touch sets a new ttl on key.
func (m *Memory) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	s := m.shard(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entry(ctx, key)
	if e == nil {
		return false, nil
	}
	e.expires = expiry(ctx, ttl)
	return true, nil
}

// Flush removes every value; locks stay (see FlushLocks).
func (m *Memory) Flush(context.Context) error {
	for i := range m.shards {
		s := &m.shards[i]
		s.mu.Lock()
		clear(s.items)
		s.head.prev, s.head.next = &s.head, &s.head
		s.used = 0
		s.mu.Unlock()
	}
	return nil
}

// FlushLocks removes every lock.
func (m *Memory) FlushLocks(context.Context) error {
	m.lmu.Lock()
	defer m.lmu.Unlock()
	clear(m.locks)
	return nil
}

// HasSeparateLockStore reports true: the locks are kept apart from the
// values.
func (m *Memory) HasSeparateLockStore() bool { return true }

// Len returns the number of entries held, expired ones not yet dropped
// included.
func (m *Memory) Len() int {
	n := 0
	for i := range m.shards {
		s := &m.shards[i]
		s.mu.Lock()
		n += len(s.items)
		s.mu.Unlock()
	}
	return n
}

// Size returns the bytes counted against MaxBytes.
func (m *Memory) Size() int64 {
	var n int64
	for i := range m.shards {
		s := &m.shards[i]
		s.mu.Lock()
		n += s.used
		s.mu.Unlock()
	}
	return n
}

// TagSet returns a tag set of names kept in the store.
func (m *Memory) TagSet(names []string) TagSet { return NewTagSet(m, names) }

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
	d.m.lmu.Lock()
	defer d.m.lmu.Unlock()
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
	d.m.lmu.Lock()
	defer d.m.lmu.Unlock()
	l, ok := d.current(ctx, name)
	if !ok || l.owner != owner {
		return false, nil
	}
	delete(d.m.locks, name)
	return true, nil
}

func (d memoryLocks) ForceRelease(_ context.Context, name string) error {
	d.m.lmu.Lock()
	defer d.m.lmu.Unlock()
	delete(d.m.locks, name)
	return nil
}

func (d memoryLocks) CurrentOwner(ctx context.Context, name string) (string, bool, error) {
	d.m.lmu.Lock()
	defer d.m.lmu.Unlock()
	l, ok := d.current(ctx, name)
	return l.owner, ok, nil
}

func (d memoryLocks) Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	d.m.lmu.Lock()
	defer d.m.lmu.Unlock()
	l, ok := d.current(ctx, name)
	if !ok || l.owner != owner {
		return false, nil
	}
	l.expires = expiry(ctx, ttl)
	d.m.locks[name] = l
	return true, nil
}
