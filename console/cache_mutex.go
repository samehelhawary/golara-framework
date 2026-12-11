package console

import (
	"context"
	"time"
)

// MutexStore is the part of a cache store CacheMutex uses when the store has
// no locks. The cache package's stores implement it.
type MutexStore interface {
	Get(ctx context.Context, key string) (value []byte, ok bool, err error)
	Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error)
	Forget(ctx context.Context, key string) (bool, error)
}

// MutexLock is the part of a cache lock CacheMutex uses. The cache
// package's locks implement it.
type MutexLock interface {
	Get(ctx context.Context) (bool, error)
	Release(ctx context.Context) (bool, error)
	ForceRelease(ctx context.Context) error
}

// LockFunc returns a lock on name held for ttl once acquired (0: until
// released): a cache store's Lock method.
type LockFunc func(name string, ttl time.Duration) MutexLock

// CacheResolver returns the named cache store ("" for the default) and, when
// the store provides atomic locks, its LockFunc; locks is nil otherwise.
type CacheResolver func(ctx context.Context, store string) (s MutexStore, locks LockFunc, err error)

// CacheMutex is a Mutex kept in a cache store, the source framework's
// CacheCommandMutex. Unlike FileMutex it isolates runs across machines that
// share the store. It takes an atomic lock when the store provides locks,
// and otherwise adds the key, which fails while it exists.
type CacheMutex struct {
	// Resolve returns the cache store.
	Resolve CacheResolver
	// Store names the store to use; "" is the default store.
	Store string
}

// NewCacheMutex returns a CacheMutex on the default store.
func NewCacheMutex(resolve CacheResolver) *CacheMutex {
	return &CacheMutex{Resolve: resolve}
}

// UseStore selects the named store and returns the mutex, the source
// framework's useStore.
func (m *CacheMutex) UseStore(store string) *CacheMutex {
	m.Store = store
	return m
}

// Acquire takes the lock on name (the source framework's create) for ttl.
// release frees it when the run ends.
func (m *CacheMutex) Acquire(ctx context.Context, name string, ttl time.Duration) (release func(), ok bool, err error) {
	store, locks, err := m.Resolve(ctx, m.Store)
	if err != nil {
		return nil, false, err
	}
	if locks != nil {
		lock := locks(name, ttl)
		got, err := lock.Get(ctx)
		if err != nil || !got {
			return nil, false, err
		}
		return func() { _, _ = lock.Release(context.WithoutCancel(ctx)) }, true, nil
	}
	added, err := store.Add(ctx, name, []byte("1"), ttl)
	if err != nil || !added {
		return nil, false, err
	}
	return func() { _, _ = store.Forget(context.WithoutCancel(ctx), name) }, true, nil
}

// Exists reports whether a run holds the lock on name.
func (m *CacheMutex) Exists(ctx context.Context, name string) (bool, error) {
	store, locks, err := m.Resolve(ctx, m.Store)
	if err != nil {
		return false, err
	}
	if locks != nil {
		lock := locks(name, 0)
		got, err := lock.Get(ctx)
		if err != nil {
			return false, err
		}
		if got {
			_, err := lock.Release(ctx)
			return false, err
		}
		return true, nil
	}
	_, ok, err := store.Get(ctx, name)
	return ok, err
}

// Forget frees the lock on name whoever holds it.
func (m *CacheMutex) Forget(ctx context.Context, name string) error {
	store, locks, err := m.Resolve(ctx, m.Store)
	if err != nil {
		return err
	}
	if locks != nil {
		return locks(name, 0).ForceRelease(ctx)
	}
	_, err = store.Forget(ctx, name)
	return err
}
