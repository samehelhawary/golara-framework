package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// fakeEnv runs a store on a fake clock that the fake sleeper advances.
func fakeEnv(t *testing.T, s LockStore) env {
	clock := chrono.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	support.FakeSleep(t).SyncClock(clock)
	return env{
		store:      s,
		ctx:        chrono.WithClock(context.Background(), clock),
		travel:     func(d time.Duration) { clock.Travel(d) },
		blockSleep: 250 * time.Millisecond,
	}
}

func TestMemory(t *testing.T) {
	runScenarios(t, func(t *testing.T) env { return fakeEnv(t, NewMemory()) })
}

// Source: CacheArrayStoreTest::testLocksCanBeFlushed / testItemsCanBeFlushed.
func TestMemoryFlush(t *testing.T) {
	e := fakeEnv(t, NewMemory())
	m := e.store.(*Memory)
	check(t, m.Put(e.ctx, "a", []byte("1"), 0))
	want(t, yes(t)(m.Lock("l", 0).Get(e.ctx)), true, "get")
	m.Flush()
	if _, ok, _ := m.Get(e.ctx, "a"); ok {
		t.Error("value survived flush")
	}
	want(t, yes(t)(m.Lock("l", 0).Get(e.ctx)), true, "lock after flush")
}

// Source: CacheArrayStoreTest::testValuesAreNotStoredByReference.
func TestMemoryCopiesValues(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	v := []byte("abc")
	check(t, m.Put(ctx, "k", v, 0))
	v[0] = 'x'
	got, _, _ := m.Get(ctx, "k")
	got[1] = 'y'
	again, _, _ := m.Get(ctx, "k")
	if string(again) != "abc" {
		t.Errorf("value = %q", again)
	}
}

// Source: CacheArrayStoreTest::testLockExpirationLowerBoundary.
func TestMemoryLockExpirationBoundary(t *testing.T) {
	e := fakeEnv(t, NewMemory())
	l := e.store.Lock("foo", time.Second)
	want(t, yes(t)(l.Get(e.ctx)), true, "get")
	e.travel(999 * time.Millisecond)
	want(t, yes(t)(e.store.Lock("foo", time.Second).Get(e.ctx)), false, "get before expiry")
	e.travel(time.Millisecond)
	want(t, yes(t)(e.store.Lock("foo", time.Second).Get(e.ctx)), true, "get at expiry")
}

// Source: NoLockTest::testLocksCanAlwaysBeAcquiredAndReleased / testLocksCanBlockForSeconds.
func TestNullStore(t *testing.T) {
	ctx := context.Background()
	var s Null
	l := s.Lock("foo", 10*time.Second)
	want(t, yes(t)(l.Get(ctx)), true, "get")
	want(t, yes(t)(s.Lock("foo", 10*time.Second).Get(ctx)), true, "second get")
	want(t, yes(t)(l.Release(ctx)), true, "release")
	check(t, l.BetweenBlockedAttemptsSleepFor(time.Millisecond).Block(ctx, time.Second))
	want(t, yes(t)(l.IsLocked(ctx)), false, "locked")
	want(t, yes(t)(s.RestoreLock("foo", "o").IsOwnedByCurrentProcess(ctx)), true, "owned")
	want(t, yes(t)(l.Refresh(ctx)), true, "refresh")
	check(t, l.ForceRelease(ctx))
	check(t, s.Put(ctx, "a", []byte("1"), 0))
	if _, ok, _ := s.Get(ctx, "a"); ok {
		t.Error("null store kept a value")
	}
	want(t, yes(t)(s.Add(ctx, "a", nil, 0)), false, "add")
	want(t, yes(t)(s.Forget(ctx, "a")), true, "forget")
	if n := num(t)(s.Increment(ctx, "a", 1)); n != 0 {
		t.Errorf("increment = %d", n)
	}
}

// Block honours ctx and BlockWith reports a timeout without running fn.
func TestBlockContext(t *testing.T) {
	m := NewMemory()
	ctx, cancel := context.WithCancel(context.Background())
	held := m.Lock("x", 0)
	want(t, yes(t)(held.Get(ctx)), true, "get")
	cancel()
	if err := m.Lock("x", 0).BetweenBlockedAttemptsSleepFor(time.Millisecond).Block(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	ran := false
	err := BlockWith(context.Background(), m.Lock("x", 0).BetweenBlockedAttemptsSleepFor(time.Millisecond), 5*time.Millisecond,
		func(context.Context) error { ran = true; return nil })
	if !errors.Is(err, ErrLockTimeout) || ran {
		t.Errorf("err = %v, ran = %v", err, ran)
	}
	if NewLock(memoryLocks{m}, "y", 0, "").Owner() == "" {
		t.Error("no random owner")
	}
}
