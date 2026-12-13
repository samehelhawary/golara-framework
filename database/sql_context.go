package database

import "context"

// requestContexter is a context that wraps a request's context, such as
// a pooled *http.Ctx, and can return it.
type requestContexter interface {
	Context() context.Context
}

// sqlContext returns the context to hand to database/sql. database/sql
// keeps watching the context of a query's rows and of a transaction in a
// goroutine of its own, which may run after the request has ended. A
// request's *http.Ctx is pooled and reset when the request ends, so that
// goroutine must get the request's own context, which does not change,
// rather than the Ctx; cancellation and deadlines are the same.
func sqlContext(ctx context.Context) context.Context {
	if rc, ok := ctx.(requestContexter); ok {
		if inner := rc.Context(); inner != nil {
			return inner
		}
	}
	return ctx
}
