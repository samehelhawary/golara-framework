package cache

import (
	"context"
	"errors"
	"time"
)

// ErrNotInteger is returned by Increment when the stored value is not an
// integer.
var ErrNotInteger = errors.New("cache: value is not an integer")

// Store keeps values by key. A ttl of 0 or less stores a value without
// expiry (the source framework's forever). Values are raw bytes; the
// typed helpers that encode values live above the stores.
type Store interface {
	// Get returns the value at key, with ok false when it is missing or
	// expired.
	Get(ctx context.Context, key string) (value []byte, ok bool, err error)
	// Put stores value at key.
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	// Add stores value at key only when the key is missing or expired,
	// and reports whether it did.
	Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error)
	// Forget removes key and reports whether it existed.
	Forget(ctx context.Context, key string) (bool, error)
	// Increment adds by to the integer at key and returns the new value.
	// A missing key starts at 0 and is stored without expiry; an existing
	// key keeps its expiry.
	Increment(ctx context.Context, key string, by int64) (int64, error)
}

// LockStore is a store that also provides locks: what the queue and the
// scheduler use for unique jobs, overlapping prevention and their
// signals.
type LockStore interface {
	Store
	LockProvider
}

// ttlSeconds is the source framework's whole-second time to live: at
// least one second for a positive ttl.
func ttlSeconds(ttl time.Duration) int64 {
	if ttl <= 0 {
		return 0
	}
	s := int64((ttl + time.Second - 1) / time.Second)
	return max(s, 1)
}
