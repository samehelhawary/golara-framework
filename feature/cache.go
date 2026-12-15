package feature

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/samehelhawary/golara-framework/http"
)

// requestCache holds the values one request has read, so a page that
// checks a feature several times reads the store once. Outside a request
// nothing is cached.
type requestCache struct {
	mu     sync.Mutex
	values map[[2]string]json.RawMessage
}

type cacheKey struct{ m *Manager }

// cacheFor returns the cache of the request ctx belongs to, or nil.
func (m *Manager) cacheFor(ctx context.Context) *requestCache {
	c := http.FromContext(ctx)
	if c == nil {
		return nil
	}
	if v, ok := c.Get(cacheKey{m}); ok {
		return v.(*requestCache)
	}
	rc := &requestCache{values: map[[2]string]json.RawMessage{}}
	c.Set(cacheKey{m}, rc)
	return rc
}

// flushRequestCache forgets what the request read, after a change to
// many scopes.
func (m *Manager) flushRequestCache(ctx context.Context) {
	if rc := m.cacheFor(ctx); rc != nil {
		rc.mu.Lock()
		clear(rc.values)
		rc.mu.Unlock()
	}
}

func (rc *requestCache) get(name, scope string) (json.RawMessage, bool) {
	if rc == nil {
		return nil, false
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	v, ok := rc.values[[2]string{name, scope}]
	return v, ok
}

func (rc *requestCache) put(name, scope string, v json.RawMessage) {
	if rc == nil {
		return
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.values[[2]string{name, scope}] = v
}

func (rc *requestCache) forget(name, scope string) {
	if rc == nil {
		return
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	delete(rc.values, [2]string{name, scope})
}
