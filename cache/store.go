package cache

import (
	"context"
	"errors"
	"time"
)

// ErrNotInteger is returned by Increment when the stored value is not an
// integer.
var ErrNotInteger = errors.New("cache: value is not an integer")

// Store keeps values by key: the source framework's Store contract. A ttl
// of 0 or less stores a value without expiry (the source framework's
// forever). Values are raw bytes; the Repository and the typed helpers
// that encode values live above the stores.
type Store interface {
	// Get returns the value at key, with ok false when it is missing or
	// expired.
	Get(ctx context.Context, key string) (value []byte, ok bool, err error)
	// Many returns the values at keys; missing and expired keys are not
	// in the map.
	Many(ctx context.Context, keys []string) (map[string][]byte, error)
	// Put stores value at key.
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	// PutMany stores every value with the same ttl.
	PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error
	// Add stores value at key only when the key is missing or expired,
	// and reports whether it did.
	Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error)
	// Forget removes key and reports whether it existed.
	Forget(ctx context.Context, key string) (bool, error)
	// Increment adds by to the integer at key and returns the new value.
	// A missing key starts at 0 and is stored without expiry; an existing
	// key keeps its expiry.
	Increment(ctx context.Context, key string, by int64) (int64, error)
	// Decrement subtracts by from the integer at key, as Increment.
	Decrement(ctx context.Context, key string, by int64) (int64, error)
	// Forever stores value at key without expiry.
	Forever(ctx context.Context, key string, value []byte) error
	// Touch sets a new ttl on an existing key (0 or less: no expiry) and
	// reports whether the key existed.
	Touch(ctx context.Context, key string, ttl time.Duration) (bool, error)
	// Flush removes every value of the store.
	Flush(ctx context.Context) error
}

// LockStore is a store that also provides locks: what the queue and the
// scheduler use for unique jobs, overlapping prevention and their
// signals.
type LockStore interface {
	Store
	LockProvider
}

// LockFlusher is a store whose locks can be removed at once: the source
// framework's CanFlushLocks.
type LockFlusher interface {
	// FlushLocks removes every lock. It fails with ErrLocksShared when
	// the locks live with the values (flushing them would flush values).
	FlushLocks(ctx context.Context) error
	// HasSeparateLockStore reports whether the locks live apart from the
	// values.
	HasSeparateLockStore() bool
}

// TagStore is a store that supports tags (the source framework's
// TaggableStore and RedisStore::tags).
type TagStore interface {
	Store
	// TagSet returns the tag set of names on the store.
	TagSet(names []string) TagSet
}

// StaleTagFlusher is a store that can remove the expired entries of its
// tag sets (the source framework's flushStaleTags, Redis only).
type StaleTagFlusher interface {
	FlushStaleTags(ctx context.Context) error
}

// ErrLocksShared is returned by FlushLocks when the locks live with the
// values.
var ErrLocksShared = errors.New("cache: flushing locks is only supported when the lock store is separate from the cache store")

// ttlSeconds is the source framework's whole-second time to live: at
// least one second for a positive ttl.
func ttlSeconds(ttl time.Duration) int64 {
	if ttl <= 0 {
		return 0
	}
	s := int64(ttl / time.Second)
	if ttl%time.Second != 0 {
		s++
	}
	return s
}

// manyEach is the source framework's RetrievesMultipleKeys::many: one Get
// per key.
func manyEach(ctx context.Context, s Store, keys []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	for _, k := range keys {
		v, ok, err := s.Get(ctx, k)
		if err != nil {
			return nil, err
		}
		if ok {
			out[k] = v
		}
	}
	return out, nil
}

// putManyEach is RetrievesMultipleKeys::putMany: one Put per value.
func putManyEach(ctx context.Context, s Store, values map[string][]byte, ttl time.Duration) error {
	for k, v := range values {
		if err := s.Put(ctx, k, v, ttl); err != nil {
			return err
		}
	}
	return nil
}
