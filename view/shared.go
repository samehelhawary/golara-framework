package view

import (
	"context"
	"maps"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/katana"
)

// Data shared with every view (the source framework's View::share).
// Global values are set at boot with Share and read without a lock;
// per-request values travel in the context (WithShared), so concurrent
// requests never see each other's.
var (
	shareMu sync.Mutex
	shared  atomic.Pointer[map[string]any]
)

// Share makes value available to every view as shared(key). Call it at
// boot (a provider's Boot); it is safe at any time, each call copying the
// shared map.
func Share(key string, value any) {
	ShareMany(map[string]any{key: value})
}

// ShareMany shares every entry of values (View::share with an array).
func ShareMany(values map[string]any) {
	shareMu.Lock()
	defer shareMu.Unlock()
	next := map[string]any{}
	if cur := shared.Load(); cur != nil {
		next = maps.Clone(*cur)
	}
	maps.Copy(next, values)
	shared.Store(&next)
}

type sharedKey struct{}

// WithShared returns a context carrying key=value as shared view data
// for this request only; it wins over a global value of the same key.
// The context's map is copied, never changed in place.
func WithShared(ctx context.Context, key string, value any) context.Context {
	next := map[string]any{key: value}
	if cur, ok := ctx.Value(sharedKey{}).(map[string]any); ok {
		next = maps.Clone(cur)
		next[key] = value
	}
	return context.WithValue(ctx, sharedKey{}, next)
}

// SharedValue returns the shared value key for ctx: the request's (from
// WithShared), else the global one (from Share).
func SharedValue(ctx context.Context, key string) (any, bool) {
	if ctx != nil {
		if m, ok := ctx.Value(sharedKey{}).(map[string]any); ok {
			if v, ok := m[key]; ok {
				return v, true
			}
		}
	}
	if cur := shared.Load(); cur != nil {
		v, ok := (*cur)[key]
		return v, ok
	}
	return nil, false
}

// Shared returns the shared value key for the render (nil when unset): a
// template's shared("key").
func Shared(w *katana.Writer, key string) any {
	v, _ := SharedValue(w.Context(), key)
	return v
}

// AllShared returns every shared value visible from ctx (global values
// overridden by the request's), as View::getShared does.
func AllShared(ctx context.Context) map[string]any {
	out := map[string]any{}
	if cur := shared.Load(); cur != nil {
		maps.Copy(out, *cur)
	}
	if ctx != nil {
		if m, ok := ctx.Value(sharedKey{}).(map[string]any); ok {
			maps.Copy(out, m)
		}
	}
	return out
}
