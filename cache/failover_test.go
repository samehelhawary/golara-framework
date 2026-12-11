package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// lockErrStore is a failing store that still has locks.
type lockErrStore struct {
	errStore
	*Memory
}

func (s lockErrStore) Get(ctx context.Context, k string) ([]byte, bool, error) {
	return s.errStore.Get(ctx, k)
}
func (s lockErrStore) Many(ctx context.Context, k []string) (map[string][]byte, error) {
	return s.errStore.Many(ctx, k)
}
func (s lockErrStore) Put(ctx context.Context, k string, v []byte, ttl time.Duration) error {
	return s.errStore.Put(ctx, k, v, ttl)
}
func (s lockErrStore) PutMany(ctx context.Context, v map[string][]byte, ttl time.Duration) error {
	return s.errStore.PutMany(ctx, v, ttl)
}
func (s lockErrStore) Add(ctx context.Context, k string, v []byte, ttl time.Duration) (bool, error) {
	return s.errStore.Add(ctx, k, v, ttl)
}
func (s lockErrStore) Forget(ctx context.Context, k string) (bool, error) {
	return s.errStore.Forget(ctx, k)
}
func (s lockErrStore) Increment(ctx context.Context, k string, by int64) (int64, error) {
	return s.errStore.Increment(ctx, k, by)
}
func (s lockErrStore) Decrement(ctx context.Context, k string, by int64) (int64, error) {
	return s.errStore.Decrement(ctx, k, by)
}
func (s lockErrStore) Forever(ctx context.Context, k string, v []byte) error {
	return s.errStore.Forever(ctx, k, v)
}
func (s lockErrStore) Touch(ctx context.Context, k string, ttl time.Duration) (bool, error) {
	return s.errStore.Touch(ctx, k, ttl)
}
func (s lockErrStore) Flush(ctx context.Context) error { return s.errStore.Flush(ctx) }

func TestFailoverStore(t *testing.T) {
	// The store contract, through a failing store then a memory store.
	runScenarios(t, func(t *testing.T) env {
		mem := NewMemory()
		f := NewFailover([]string{"bad", "mem"}, func(n string) (LockStore, error) {
			if n == "bad" {
				return lockErrStore{Memory: NewMemory()}, nil
			}
			return mem, nil
		}, nil)
		e := fakeEnv(t, f)
		// Locks come from the first store; use the memory one for the lock scenarios.
		e.store = struct {
			Store
			LockProvider
		}{f, mem}
		return e
	})
}

// Source: Integration\Cache\FailoverStoreTest, CacheFailoverStoreTest.
func TestFailover(t *testing.T) {
	ctx := context.Background()
	d := events.New()
	var failed []string
	events.Listen(d, func(_ context.Context, e CacheFailedOver) error {
		failed = append(failed, e.StoreName+":"+e.Err.Error())
		return nil
	})
	mem := NewMemory()
	bad := lockErrStore{Memory: NewMemory()}
	f := NewFailover([]string{"missing", "bad", "mem"}, func(n string) (LockStore, error) {
		switch n {
		case "bad":
			return bad, nil
		case "mem":
			return mem, nil
		}
		return nil, errors.New("not defined")
	}, d)
	if len(f.Stores()) != 3 {
		t.Error("Stores")
	}
	r := NewRepository(f)
	check(t, r.Put(ctx, "k", []byte("v"), time.Minute))
	if v, _ := value(ctx, t, r, "k"); v != "v" {
		t.Errorf("value = %q", v)
	}
	// testFailoverCacheDispatchesEventOnlyOnce.
	if len(failed) != 2 || failed[0] != "missing:not defined" || failed[1] != "bad:boom" {
		t.Errorf("failed over = %v", failed)
	}
	// Tags are kept in the failover store.
	tagged, err := r.Tags("t")
	check(t, err)
	check(t, tagged.Put(ctx, "x", []byte("1"), time.Minute))
	if v, _ := value(ctx, t, tagged, "x"); v != "1" {
		t.Errorf("tagged = %q", v)
	}
	// Locks come from the first store that resolves (bad, whose locks work).
	l, err := r.Lock("job", time.Minute)
	check(t, err)
	want(t, yes(t)(l.Get(ctx)), true, "lock")
	rl, _ := r.RestoreLock("job", l.Owner())
	want(t, yes(t)(rl.IsOwnedByCurrentProcess(ctx)), true, "restore")
	// testFlushLocksCallsFlushLocksOnAllBackingStores / testImplementsCanFlushLocks.
	if !f.HasSeparateLockStore() {
		t.Error("HasSeparateLockStore")
	}
	check(t, mem.Lock("m", time.Minute).ForceRelease(ctx))
	want(t, yes(t)(mem.Lock("m", time.Minute).Get(ctx)), true, "mem lock")
	if err := r.FlushLocks(ctx); err == nil {
		t.Error("FlushLocks hid the missing store")
	}
	want(t, yes(t)(mem.Lock("m", time.Minute).Get(ctx)), true, "mem lock flushed")
	check(t, f.FlushStaleTags(ctx))
	check(t, r.Flush(ctx))
	if _, ok := value(ctx, t, r, "k"); ok {
		t.Error("failover flush kept a value")
	}

	// All failing: the last error.
	none := NewFailover([]string{"bad"}, func(string) (LockStore, error) { return lockErrStore{Memory: NewMemory()}, nil }, nil)
	if _, _, err := none.Get(ctx, "k"); !errors.Is(err, errBoom) {
		t.Errorf("all failing = %v", err)
	}
	empty := NewFailover(nil, nil, nil)
	if _, _, err := empty.Get(ctx, "k"); !errors.Is(err, ErrAllStoresFailed) {
		t.Errorf("no stores = %v", err)
	}
	if _, err := empty.Lock("x", 0).Get(ctx); !errors.Is(err, ErrLocksNotSupported) {
		t.Errorf("lock without stores = %v", err)
	}
}
