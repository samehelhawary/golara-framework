package feature

import (
	"encoding/json"
	"maps"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/support"
)

var fakes atomic.Pointer[map[string]json.RawMessage]

// Fake gives features fixed values for every scope until the test ends,
// in every manager, whether the application booted before or after:
//
//	feature.Fake(t, map[string]any{"new-dashboard": true, "purchase-button": "blue"})
//
// Nothing is stored, and features not named resolve as usual. A second
// Fake in the same test adds to the first. Not for parallel tests.
func Fake(t support.TB, values map[string]any) {
	t.Helper()
	prev := fakes.Load()
	next := map[string]json.RawMessage{}
	if prev != nil {
		maps.Copy(next, *prev)
	}
	for name, v := range values {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Errorf("feature.Fake: %s: %v", name, err)
			continue
		}
		next[name] = raw
	}
	fakes.Store(&next)
	t.Cleanup(func() { fakes.Store(prev) })
}

func fakeValue(name string) (json.RawMessage, bool) {
	p := fakes.Load()
	if p == nil {
		return nil, false
	}
	v, ok := (*p)[name]
	return v, ok
}
