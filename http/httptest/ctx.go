package httptest

import (
	stdhttp "net/http"
	stdhttptest "net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
)

var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// CtxOption configures a Ctx built by NewCtx.
type CtxOption func(c *http.Ctx)

// WithSession attaches s as the request's session, as the StartSession
// middleware does.
func WithSession(s http.Session) CtxOption {
	return func(c *http.Ctx) { httpKit.SetSession(c, s) }
}

// WithParam adds the route parameter key with value, as the router does for
// a matched route.
func WithParam(key, value string) CtxOption {
	return func(c *http.Ctx) { httpKit.AddParam(c, key, value) }
}

// NewCtx returns a Ctx for r that writes to w, to call a handler or a
// helper that takes a *http.Ctx directly in a unit test. w may be nil, in
// which case a fresh recorder is used. The Ctx is released when the test
// ends; it must not be used afterwards.
//
//	w := httptest.NewRecorder()
//	c := htest.NewCtx(t, w, htest.NewRequest("GET", "/posts/1", nil), htest.WithParam("post", "1"))
//	err := show(c)
func NewCtx(t testing.TB, w stdhttp.ResponseWriter, r *stdhttp.Request, opts ...CtxOption) *http.Ctx {
	t.Helper()
	if w == nil {
		w = stdhttptest.NewRecorder()
	}
	c := httpKit.Acquire(w, r)
	t.Cleanup(func() { httpKit.Release(c) })
	for _, o := range opts {
		o(c)
	}
	return c
}
