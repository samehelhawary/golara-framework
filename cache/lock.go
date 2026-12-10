package cache

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// ErrLockTimeout is returned by Block when the lock could not be acquired
// in time: the source framework's LockTimeoutException.
var ErrLockTimeout = errors.New("cache: timed out waiting for the lock")

// ErrRefreshUnsupported is returned by Refresh on a lock that cannot be
// refreshed.
var ErrRefreshUnsupported = errors.New("cache: this lock driver does not support refreshing locks")

// DefaultBlockSleep is how long Block waits between attempts by default.
const DefaultBlockSleep = 250 * time.Millisecond

// Lock is an atomic lock: one owner holds it at a time, until it releases
// it or its time to live passes.
type Lock interface {
	// Get acquires the lock if it is free, without waiting.
	Get(ctx context.Context) (bool, error)
	// Block waits up to wait for the lock, trying again every
	// BlockSleep; it returns ErrLockTimeout when the time is up and
	// ctx.Err() when ctx ends first.
	Block(ctx context.Context, wait time.Duration) error
	// Release frees the lock if this owner holds it.
	Release(ctx context.Context) (bool, error)
	// ForceRelease frees the lock whoever holds it.
	ForceRelease(ctx context.Context) error
	// Refresh resets the lock's time to live (to ttl, or the lock's own)
	// if this owner holds it and it has not expired.
	Refresh(ctx context.Context, ttl ...time.Duration) (bool, error)
	// Owner returns the owner token of this lock value.
	Owner() string
	// IsLocked reports whether anyone holds the lock.
	IsLocked(ctx context.Context) (bool, error)
	// IsOwnedByCurrentProcess reports whether this owner holds the lock.
	IsOwnedByCurrentProcess(ctx context.Context) (bool, error)
	// IsOwnedBy reports whether owner holds the lock.
	IsOwnedBy(ctx context.Context, owner string) (bool, error)
	// BetweenBlockedAttemptsSleepFor sets the wait between Block's
	// attempts and returns the lock.
	BetweenBlockedAttemptsSleepFor(d time.Duration) Lock
}

// LockProvider creates locks: the source framework's LockProvider stores.
type LockProvider interface {
	// Lock returns a lock on name held for ttl once acquired (0: until
	// released). Without an owner a random one is generated.
	Lock(name string, ttl time.Duration, owner ...string) Lock
	// RestoreLock returns the lock on name for an owner token from
	// another process, to release it there.
	RestoreLock(name, owner string) Lock
}

// WithLock acquires the lock without waiting and, when it did, runs fn
// and releases the lock: the source framework's get($callback). acquired
// reports whether fn ran.
func WithLock(ctx context.Context, l Lock, fn func(ctx context.Context) error) (acquired bool, err error) {
	ok, err := l.Get(ctx)
	if err != nil || !ok {
		return false, err
	}
	defer func() {
		if _, rerr := l.Release(ctx); err == nil {
			err = rerr
		}
	}()
	return true, fn(ctx)
}

// BlockWith waits up to wait for the lock, runs fn and releases the lock:
// the source framework's block($seconds, $callback).
func BlockWith(ctx context.Context, l Lock, wait time.Duration, fn func(ctx context.Context) error) (err error) {
	if err := l.Block(ctx, wait); err != nil {
		return err
	}
	defer func() {
		if _, rerr := l.Release(ctx); err == nil {
			err = rerr
		}
	}()
	return fn(ctx)
}

// LockDriver is the store-specific part of a lock; NewLock adds the
// rest. Stores implement it to provide locks.
type LockDriver interface {
	// Acquire takes the lock for owner if it is free (or expired), for
	// ttl (0: no expiry).
	Acquire(ctx context.Context, name, owner string, ttl time.Duration) (bool, error)
	// Release frees the lock if owner holds it.
	Release(ctx context.Context, name, owner string) (bool, error)
	// ForceRelease frees the lock.
	ForceRelease(ctx context.Context, name string) error
	// CurrentOwner returns the holder of the lock, or ok false.
	CurrentOwner(ctx context.Context, name string) (owner string, ok bool, err error)
	// Refresh resets the time to live if owner holds the lock; drivers
	// that cannot return ErrRefreshUnsupported.
	Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error)
}

// NewLock returns a lock on name for owner (random when empty) backed by
// d.
func NewLock(d LockDriver, name string, ttl time.Duration, owner string) Lock {
	if owner == "" {
		owner = str.Random(16)
	}
	l := &driverLock{d: d, name: name, owner: owner, ttl: ttl}
	l.sleep.Store(int64(DefaultBlockSleep))
	return l
}

type driverLock struct {
	d     LockDriver
	name  string
	owner string
	ttl   time.Duration
	sleep atomic.Int64
}

func (l *driverLock) Get(ctx context.Context) (bool, error) {
	return l.d.Acquire(ctx, l.name, l.owner, l.ttl)
}

func (l *driverLock) Block(ctx context.Context, wait time.Duration) error {
	start := chrono.Now(ctx)
	sleep := time.Duration(l.sleep.Load())
	for {
		ok, err := l.d.Acquire(ctx, l.name, l.owner, l.ttl)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		// The source gives up when another sleep would pass the deadline.
		if chrono.Now(ctx).Sub(start)+sleep >= wait {
			return ErrLockTimeout
		}
		if err := support.Sleep(ctx, sleep); err != nil {
			return err
		}
	}
}

func (l *driverLock) Release(ctx context.Context) (bool, error) {
	return l.d.Release(ctx, l.name, l.owner)
}

func (l *driverLock) ForceRelease(ctx context.Context) error { return l.d.ForceRelease(ctx, l.name) }

func (l *driverLock) Refresh(ctx context.Context, ttl ...time.Duration) (bool, error) {
	t := l.ttl
	if len(ttl) > 0 {
		t = ttl[0]
	}
	return l.d.Refresh(ctx, l.name, l.owner, t)
}

func (l *driverLock) Owner() string { return l.owner }

func (l *driverLock) IsLocked(ctx context.Context) (bool, error) {
	_, ok, err := l.d.CurrentOwner(ctx, l.name)
	return ok, err
}

func (l *driverLock) IsOwnedByCurrentProcess(ctx context.Context) (bool, error) {
	return l.IsOwnedBy(ctx, l.owner)
}

func (l *driverLock) IsOwnedBy(ctx context.Context, owner string) (bool, error) {
	cur, ok, err := l.d.CurrentOwner(ctx, l.name)
	return ok && cur == owner, err
}

func (l *driverLock) BetweenBlockedAttemptsSleepFor(d time.Duration) Lock {
	l.sleep.Store(int64(d))
	return l
}

// NoLock returns a lock that is always acquired and never held: the
// source framework's NoLock, for the null store. IsLocked is false, and
// the lock counts as owned by its owner.
func NoLock(name string, ttl time.Duration, owner ...string) Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	l := NewLock(nil, name, ttl, o).(*driverLock)
	l.d = noLockDriver{owner: l.owner}
	return noLock{l}
}

type noLock struct{ *driverLock }

func (noLock) IsLocked(context.Context) (bool, error) { return false, nil }

func (l noLock) BetweenBlockedAttemptsSleepFor(d time.Duration) Lock {
	l.driverLock.BetweenBlockedAttemptsSleepFor(d)
	return l
}

type noLockDriver struct{ owner string }

func (noLockDriver) Acquire(context.Context, string, string, time.Duration) (bool, error) {
	return true, nil
}

func (noLockDriver) Release(context.Context, string, string) (bool, error) { return true, nil }

func (noLockDriver) ForceRelease(context.Context, string) error { return nil }

func (d noLockDriver) CurrentOwner(context.Context, string) (string, bool, error) {
	return d.owner, true, nil
}

func (noLockDriver) Refresh(context.Context, string, string, time.Duration) (bool, error) {
	return true, nil
}
