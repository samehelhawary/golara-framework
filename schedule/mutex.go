package schedule

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
)

// EventMutex prevents overlapping runs of an event, the source
// framework's EventMutex.
type EventMutex interface {
	// Create acquires the event's overlap lock and reports whether it
	// did.
	Create(ctx context.Context, e *Event) (bool, error)
	// Exists reports whether the overlap lock is held.
	Exists(ctx context.Context, e *Event) (bool, error)
	// Forget releases the overlap lock.
	Forget(ctx context.Context, e *Event) error
}

// SchedulingMutex lets one server take an event's run at a due time, the
// source framework's SchedulingMutex.
type SchedulingMutex interface {
	// Create acquires the lock for the event at t and reports whether
	// this server takes the run.
	Create(ctx context.Context, e *Event, t time.Time) (bool, error)
	// Exists reports whether a server took the run at t.
	Exists(ctx context.Context, e *Event, t time.Time) (bool, error)
}

// CacheEventMutex is the EventMutex on cache locks: the lock on the
// event's MutexName, held for its ExpiresAt.
type CacheEventMutex struct{ s *Schedule }

func (m *CacheEventMutex) lock(e *Event) (cache.Lock, error) {
	st, err := m.s.Store(m.s.cacheName)
	if err != nil {
		return nil, err
	}
	return st.Lock(e.MutexName(), e.a.expiresAt), nil
}

// Create acquires the overlap lock.
func (m *CacheEventMutex) Create(ctx context.Context, e *Event) (bool, error) {
	l, err := m.lock(e)
	if err != nil {
		return false, err
	}
	return l.Get(ctx)
}

// Exists reports whether the overlap lock is held.
func (m *CacheEventMutex) Exists(ctx context.Context, e *Event) (bool, error) {
	l, err := m.lock(e)
	if err != nil {
		return false, err
	}
	return l.IsLocked(ctx)
}

// Forget releases the overlap lock, whoever holds it.
func (m *CacheEventMutex) Forget(ctx context.Context, e *Event) error {
	l, err := m.lock(e)
	if err != nil {
		return err
	}
	return l.ForceRelease(ctx)
}

// CacheSchedulingMutex is the SchedulingMutex on cache locks: the lock on
// MutexName + the due time's hour and minute ("Hi"), held for an hour.
type CacheSchedulingMutex struct{ s *Schedule }

// SchedulingMutexName is the one-server lock's key for e at t.
func SchedulingMutexName(e *Event, t time.Time) string {
	return e.MutexName() + t.Format("1504")
}

// Create acquires the one-server lock.
func (m *CacheSchedulingMutex) Create(ctx context.Context, e *Event, t time.Time) (bool, error) {
	st, err := m.s.Store(m.s.cacheName)
	if err != nil {
		return false, err
	}
	return st.Lock(SchedulingMutexName(e, t), time.Hour).Get(ctx)
}

// Exists reports whether a server took the run at t.
func (m *CacheSchedulingMutex) Exists(ctx context.Context, e *Event, t time.Time) (bool, error) {
	st, err := m.s.Store(m.s.cacheName)
	if err != nil {
		return false, err
	}
	return st.Lock(SchedulingMutexName(e, t), time.Hour).IsLocked(ctx)
}
