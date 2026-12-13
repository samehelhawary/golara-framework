package cache_test

import (
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
)

// A store factory may resolve another store of the manager it is given.
func TestStoreFactoryResolvesAnotherStore(t *testing.T) {
	m := cache.NewManager(cache.Config{
		Default: "wrap",
		Stores: map[string]map[string]any{
			"wrap":  {"driver": "wrapper"},
			"array": {"driver": "array"},
		},
	}, nil, nil)
	m.Extend("wrapper", func(m *cache.Manager, _ string, _ map[string]any) (cache.LockStore, error) {
		return m.Store("array")
	})
	done := make(chan error, 1)
	go func() {
		_, err := m.Store("wrap")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Store deadlocked")
	}
	w, _ := m.Store("wrap")
	a, _ := m.Store("array")
	if w != a {
		t.Error("the wrapper store should be the array store")
	}
}
