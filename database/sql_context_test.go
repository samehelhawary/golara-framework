package database

import (
	"context"
	"testing"
	"time"
)

// wrappedCtx is a context that wraps a request context, as *http.Ctx does.
type wrappedCtx struct {
	outer context.Context
	inner context.Context
}

func (w wrappedCtx) Deadline() (time.Time, bool) { return w.outer.Deadline() }
func (w wrappedCtx) Done() <-chan struct{}       { return w.outer.Done() }
func (w wrappedCtx) Err() error                  { return w.outer.Err() }
func (w wrappedCtx) Value(key any) any           { return w.outer.Value(key) }
func (w wrappedCtx) Context() context.Context    { return w.inner }

func TestSQLContext(t *testing.T) {
	type key struct{}
	inner := context.WithValue(context.Background(), key{}, "request")
	if got := sqlContext(wrappedCtx{outer: context.Background(), inner: inner}); got != inner {
		t.Error("a request context wrapper was not unwrapped")
	}
	if got := sqlContext(wrappedCtx{outer: inner}); got == nil {
		t.Error("a wrapper without a request context became nil")
	}
	plain := context.Background()
	if got := sqlContext(plain); got != plain {
		t.Error("a plain context was replaced")
	}
}
