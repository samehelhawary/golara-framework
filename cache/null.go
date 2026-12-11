package cache

import (
	"context"
	"time"
)

// Null stores nothing and its locks are always acquired: the source
// framework's null store.
type Null struct{}

var (
	_ LockStore = Null{}
	_ TagStore  = Null{}
)

// Get finds nothing.
func (Null) Get(context.Context, string) ([]byte, bool, error) { return nil, false, nil }

// Many finds nothing.
func (Null) Many(context.Context, []string) (map[string][]byte, error) {
	return map[string][]byte{}, nil
}

// Put does nothing.
func (Null) Put(context.Context, string, []byte, time.Duration) error { return nil }

// PutMany does nothing.
func (Null) PutMany(context.Context, map[string][]byte, time.Duration) error { return nil }

// Add does nothing and reports false.
func (Null) Add(context.Context, string, []byte, time.Duration) (bool, error) { return false, nil }

// Forget reports true, as the source does.
func (Null) Forget(context.Context, string) (bool, error) { return true, nil }

// Increment returns 0.
func (Null) Increment(context.Context, string, int64) (int64, error) { return 0, nil }

// Decrement returns 0.
func (Null) Decrement(context.Context, string, int64) (int64, error) { return 0, nil }

// Forever does nothing.
func (Null) Forever(context.Context, string, []byte) error { return nil }

// Touch reports false.
func (Null) Touch(context.Context, string, time.Duration) (bool, error) { return false, nil }

// Flush does nothing.
func (Null) Flush(context.Context) error { return nil }

// TagSet returns a tag set of names on the null store.
func (n Null) TagSet(names []string) TagSet { return NewTagSet(n, names) }

// Lock returns a NoLock.
func (Null) Lock(name string, ttl time.Duration, owner ...string) Lock {
	return NoLock(name, ttl, owner...)
}

// RestoreLock returns a NoLock for owner.
func (Null) RestoreLock(name, owner string) Lock { return NoLock(name, 0, owner) }
