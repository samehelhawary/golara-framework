package console

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeCache is a cache store with optional atomic locks, recording the
// store names and keys it is asked for.
type fakeCache struct {
	mu      sync.Mutex
	values  map[string]time.Duration // key -> ttl
	locks   map[string]string        // name -> owner
	stores  []string
	added   []string
	locking bool
	err     error
}

func newFakeCache(locking bool) *fakeCache {
	return &fakeCache{values: map[string]time.Duration{}, locks: map[string]string{}, locking: locking}
}

func (f *fakeCache) resolve(_ context.Context, store string) (MutexStore, LockFunc, error) {
	f.mu.Lock()
	f.stores = append(f.stores, store)
	f.mu.Unlock()
	if f.err != nil {
		return nil, nil, f.err
	}
	if !f.locking {
		return f, nil, nil
	}
	return f, func(name string, _ time.Duration) MutexLock {
		f.mu.Lock()
		defer f.mu.Unlock()
		return &fakeLock{c: f, name: name, owner: name + "-" + string(rune('a'+len(f.added)))}
	}, nil
}

func (f *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.values[key]
	return []byte("1"), ok, nil
}

func (f *fakeCache) Add(_ context.Context, key string, _ []byte, ttl time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, key)
	if _, ok := f.values[key]; ok {
		return false, nil
	}
	f.values[key] = ttl
	return true, nil
}

func (f *fakeCache) Forget(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.values[key]
	delete(f.values, key)
	return ok, nil
}

type fakeLock struct {
	c     *fakeCache
	name  string
	owner string
}

func (l *fakeLock) Get(context.Context) (bool, error) {
	l.c.mu.Lock()
	defer l.c.mu.Unlock()
	l.c.added = append(l.c.added, l.name)
	if _, held := l.c.locks[l.name]; held {
		return false, nil
	}
	l.c.locks[l.name] = l.owner
	return true, nil
}

func (l *fakeLock) Release(context.Context) (bool, error) {
	l.c.mu.Lock()
	defer l.c.mu.Unlock()
	if l.c.locks[l.name] != l.owner {
		return false, nil
	}
	delete(l.c.locks, l.name)
	return true, nil
}

func (l *fakeLock) ForceRelease(context.Context) error {
	l.c.mu.Lock()
	defer l.c.mu.Unlock()
	delete(l.c.locks, l.name)
	return nil
}

const mutexName = "framework/command-command-name"

// Source: tests/Console/CacheCommandMutexTest.php testCanCreateMutex,
// testCannotCreateMutexIfAlreadyExist.
func TestCacheMutexWithoutLocks(t *testing.T) {
	ctx := context.Background()
	c := newFakeCache(false)
	m := NewCacheMutex(c.resolve)
	release, ok, err := m.Acquire(ctx, mutexName, time.Hour)
	if err != nil || !ok {
		t.Fatalf("Acquire = %v, %v", ok, err)
	}
	if c.values[mutexName] != time.Hour {
		t.Fatalf("added with ttl %v, want 1h", c.values[mutexName])
	}
	if _, ok, err := m.Acquire(ctx, mutexName, time.Hour); err != nil || ok {
		t.Fatalf("second Acquire = %v, %v; want false", ok, err)
	}
	if held, _ := m.Exists(ctx, mutexName); !held {
		t.Fatal("Exists = false while held")
	}
	release()
	if held, _ := m.Exists(ctx, mutexName); held {
		t.Fatal("Exists = true after release")
	}
	if _, ok, _ := m.Acquire(ctx, mutexName, time.Hour); !ok {
		t.Fatal("Acquire after release failed")
	}
	if err := m.Forget(ctx, mutexName); err != nil {
		t.Fatal(err)
	}
	if held, _ := m.Exists(ctx, mutexName); held {
		t.Fatal("Exists = true after Forget")
	}
	if c.stores[0] != "" {
		t.Fatalf("store = %q, want the default", c.stores[0])
	}
}

// Source: testCanCreateMutexWithCustomConnection,
// testCanCreateMutexWithCustomConnectionWithLockProvider.
func TestCacheMutexUseStore(t *testing.T) {
	for _, locking := range []bool{false, true} {
		c := newFakeCache(locking)
		m := NewCacheMutex(c.resolve).UseStore("test")
		if _, ok, err := m.Acquire(context.Background(), mutexName, time.Hour); err != nil || !ok {
			t.Fatalf("locking=%v Acquire = %v, %v", locking, ok, err)
		}
		if len(c.stores) != 1 || c.stores[0] != "test" {
			t.Fatalf("locking=%v stores = %v", locking, c.stores)
		}
	}
}

// Source: testCanCreateMutexWithLockProvider,
// testCannotCreateMutexIfAlreadyExistWithLockProvider.
func TestCacheMutexWithLocks(t *testing.T) {
	ctx := context.Background()
	c := newFakeCache(true)
	m := NewCacheMutex(c.resolve)
	release, ok, err := m.Acquire(ctx, mutexName, time.Hour)
	if err != nil || !ok {
		t.Fatalf("Acquire = %v, %v", ok, err)
	}
	if len(c.values) != 0 {
		t.Fatal("a store with locks must not use Add")
	}
	if _, ok, _ := m.Acquire(ctx, mutexName, time.Hour); ok {
		t.Fatal("second Acquire succeeded")
	}
	if held, err := m.Exists(ctx, mutexName); err != nil || !held {
		t.Fatalf("Exists = %v, %v; want true", held, err)
	}
	release()
	// Exists takes and gives back the lock when it is free.
	if held, err := m.Exists(ctx, mutexName); err != nil || held {
		t.Fatalf("Exists = %v, %v; want false", held, err)
	}
	if _, ok, _ := m.Acquire(ctx, mutexName, time.Hour); !ok {
		t.Fatal("Acquire after Exists failed: Exists kept the lock")
	}
	if err := m.Forget(ctx, mutexName); err != nil {
		t.Fatal(err)
	}
	if held, _ := m.Exists(ctx, mutexName); held {
		t.Fatal("Forget did not free the lock")
	}
}

func TestCacheMutexResolveError(t *testing.T) {
	ctx := context.Background()
	c := newFakeCache(true)
	c.err = errors.New("store down")
	m := NewCacheMutex(c.resolve)
	if _, _, err := m.Acquire(ctx, mutexName, time.Hour); err == nil {
		t.Fatal("Acquire: want error")
	}
	if _, err := m.Exists(ctx, mutexName); err == nil {
		t.Fatal("Exists: want error")
	}
	if err := m.Forget(ctx, mutexName); err == nil {
		t.Fatal("Forget: want error")
	}
}

// Source: testCommandMutexNameWithoutIsolatedMutexNameMethod,
// testCommandMutexNameWithIsolatedMutexNameMethod. The key is
// framework/command-{name}, with -{isolatableId} when the command has one.
func TestCacheMutexCommandNames(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		id, want string
	}{
		{"", "framework/command-jobs:prune"},
		{"isolated-id", "framework/command-jobs:prune-isolated-id"},
	} {
		c := newFakeCache(false)
		a := newTestApp(t)
		a.SetMutex(NewCacheMutex(c.resolve))
		cmd := &isolatedCommand{cfg: Isolation{Always: true, ID: tc.id}}
		if err := a.Register(cmd); err != nil {
			t.Fatal(err)
		}
		if _, code, err := a.Call(ctx, "jobs:prune"); code != 0 || err != nil {
			t.Fatalf("Call = %d, %v", code, err)
		}
		if len(c.added) != 1 || c.added[0] != tc.want {
			t.Fatalf("keys = %v, want [%s]", c.added, tc.want)
		}
		if len(c.values) != 0 {
			t.Fatal("the lock was not released after the run")
		}
	}
}
