package cache

import (
	"context"
	"time"
)

// Null stores nothing and its locks are always acquired: the source
// framework's null store.
type Null struct{}

var _ LockStore = Null{}

// Get finds nothing.
func (Null) Get(context.Context, string) ([]byte, bool, error) { return nil, false, nil }

// Put does nothing.
func (Null) Put(context.Context, string, []byte, time.Duration) error { return nil }

// Add does nothing and reports false.
func (Null) Add(context.Context, string, []byte, time.Duration) (bool, error) { return false, nil }

// Forget reports true, as the source does.
func (Null) Forget(context.Context, string) (bool, error) { return true, nil }

// Increment returns 0.
func (Null) Increment(context.Context, string, int64) (int64, error) { return 0, nil }

// Lock returns a NoLock.
func (Null) Lock(name string, ttl time.Duration, owner ...string) Lock {
	return NoLock(name, ttl, owner...)
}

// RestoreLock returns a NoLock for owner.
func (Null) RestoreLock(name, owner string) Lock { return NoLock(name, 0, owner) }
