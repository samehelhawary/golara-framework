package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

// mapStore is a minimal in-memory Store, standing in for the cache
// package's array store.
type mapStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

func newMapStore() *mapStore { return &mapStore{m: map[string][]byte{}} }

func (s *mapStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok, nil
}

func (s *mapStore) Put(_ context.Context, key string, value []byte, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

func (s *mapStore) Forget(_ context.Context, key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.m[key]
	delete(s.m, key)
	return ok, nil
}

// memoryResolver counts how often the store is resolved.
func memoryResolver(s Store, calls *int) StoreResolver {
	return func(context.Context) (Store, error) {
		*calls++
		return s, nil
	}
}

// Source: tests/Foundation/FoundationCacheBasedMaintenanceModeTest.php
// test_it_determines_whether_maintenance_mode_is_active.
func TestCacheDriverDeterminesActive(t *testing.T) {
	ctx := context.Background()
	store := newMapStore()
	calls := 0
	m := NewCache(memoryResolver(store, &calls), "key")
	if ok, err := m.Active(ctx); err != nil || ok {
		t.Fatalf("Active = %v, %v; want false", ok, err)
	}
	if err := store.Put(ctx, "key", []byte(`{}`), 0); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Active(ctx); err != nil || !ok {
		t.Fatalf("Active = %v, %v; want true", ok, err)
	}
	if calls != 2 {
		t.Fatalf("store resolved %d times, want 2", calls)
	}
}

// Source: test_it_retrieves_payload_from_cache, test_it_stores_payload_in_cache,
// test_it_removes_payload_from_cache.
func TestCacheDriverStoresRetrievesAndRemoves(t *testing.T) {
	ctx := context.Background()
	store := newMapStore()
	calls := 0
	m := NewCache(memoryResolver(store, &calls), "")
	if m.Key() != "illuminate:foundation:down" {
		t.Fatalf("Key = %q", m.Key())
	}
	p := Payload{Redirect: ptr("/"), Retry: RetryAfter(60), Status: 503, Except: []string{"/up"}}
	if err := m.Activate(ctx, p); err != nil {
		t.Fatal(err)
	}
	raw, ok, err := store.Get(ctx, CacheKey)
	if err != nil || !ok {
		t.Fatalf("stored = %v, %v", ok, err)
	}
	// The payload JSON is the file driver's.
	want, _ := json.MarshalIndent(p, "", "    ")
	if string(raw) != string(want) {
		t.Fatalf("stored %s, want %s", raw, want)
	}
	got, err := m.Data(ctx)
	if err != nil || got.Status != 503 || got.Retry.Seconds != 60 || got.Except[0] != "/up" {
		t.Fatalf("Data = %+v, %v", got, err)
	}
	if err := m.Deactivate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(ctx, CacheKey); ok {
		t.Fatal("payload still cached after Deactivate")
	}
	// Source: MaintenanceModeTest::testCacheMaintenanceModeAllowsRequestWhenDeactivatedWhileReadingPayload
	// relies on data() returning nothing once the key is gone.
	if _, err := m.Data(ctx); !errors.Is(err, ErrNotActive) {
		t.Fatalf("Data after Deactivate err = %v, want ErrNotActive", err)
	}
	if err := m.Deactivate(ctx); err != nil {
		t.Fatalf("second Deactivate: %v", err)
	}
}

type failingStore struct{ err error }

func (f failingStore) Get(context.Context, string) ([]byte, bool, error) { return nil, false, f.err }
func (f failingStore) Put(context.Context, string, []byte, time.Duration) error {
	return f.err
}
func (f failingStore) Forget(context.Context, string) (bool, error) { return false, f.err }

func TestCacheDriverErrors(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	bad := NewCache(func(context.Context) (Store, error) { return nil, boom }, "k")
	if err := bad.Activate(ctx, Payload{}); !errors.Is(err, boom) {
		t.Fatalf("Activate err = %v", err)
	}
	if err := bad.Deactivate(ctx); !errors.Is(err, boom) {
		t.Fatalf("Deactivate err = %v", err)
	}
	if _, err := bad.Active(ctx); !errors.Is(err, boom) {
		t.Fatalf("Active err = %v", err)
	}
	if _, err := bad.Data(ctx); !errors.Is(err, boom) {
		t.Fatalf("Data err = %v", err)
	}

	failing := NewCache(func(context.Context) (Store, error) { return failingStore{boom}, nil }, "k")
	if err := failing.Activate(ctx, Payload{}); !errors.Is(err, boom) {
		t.Fatalf("Activate err = %v", err)
	}
	if err := failing.Deactivate(ctx); !errors.Is(err, boom) {
		t.Fatalf("Deactivate err = %v", err)
	}
	if _, err := failing.Active(ctx); !errors.Is(err, boom) {
		t.Fatalf("Active err = %v", err)
	}
	if _, err := failing.Data(ctx); !errors.Is(err, boom) {
		t.Fatalf("Data err = %v", err)
	}

	store := newMapStore()
	_ = store.Put(ctx, "k", []byte("not json"), 0)
	corrupt := NewCache(func(context.Context) (Store, error) { return store, nil }, "k")
	if _, err := corrupt.Data(ctx); err == nil {
		t.Fatal("Data of corrupt payload: want error")
	}
}

// Source: MaintenanceModeManager::createCacheDriver.
func TestManagerCacheDriver(t *testing.T) {
	store := newMapStore()
	m := NewManager(t.TempDir(), func() string { return "cache" })
	ExtendCache(m, func(context.Context) (Store, error) { return store, nil })
	mode, err := m.Driver()
	if err != nil {
		t.Fatal(err)
	}
	c, ok := mode.(*Cache)
	if !ok || c.Key() != CacheKey {
		t.Fatalf("driver = %T", mode)
	}
	if err := mode.Activate(context.Background(), Payload{}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(context.Background(), CacheKey); !ok {
		t.Fatal("payload not in the store")
	}
}
