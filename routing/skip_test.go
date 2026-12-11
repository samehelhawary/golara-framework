package routing

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

// trail records which middleware ran, in order.
type trail struct {
	mu  sync.Mutex
	ran []string
}

func (tr *trail) mw(name string) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			tr.mu.Lock()
			tr.ran = append(tr.ran, name)
			tr.mu.Unlock()
			return next(c)
		}
	}
}

func (tr *trail) take() string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	s := strings.Join(tr.ran, ",")
	tr.ran = nil
	return s
}

// GlobalStamp defines its own closure, so the closure's Go name is
// ".../routing.GlobalStamp.func1".
func GlobalStamp(tr *trail) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			tr.mu.Lock()
			tr.ran = append(tr.ran, "global")
			tr.mu.Unlock()
			return next(c)
		}
	}
}

func skipRouter(tr *trail) *Router {
	r := New()
	r.AliasMiddleware("auth", Simple(tr.mw("auth")))
	r.AliasMiddleware("throttle", func(args []string) http.Middleware { return tr.mw("throttle:" + strings.Join(args, ",")) })
	r.AliasMiddleware("csrf", Simple(tr.mw("csrf")))
	r.MiddlewareGroup("web", "csrf", "auth")
	r.Use(GlobalStamp(tr))
	r.Get("/a", func(c *http.Ctx) error { return c.String(200, "a") }).Middleware("web", "throttle:60,1")
	r.Get("/b", func(c *http.Ctx) error { return c.String(200, "b") }).Middleware(tr.mw("inline"))
	return r
}

func serveCtx(ctx context.Context, t *testing.T, r *Router, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, "GET", target, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSkipMiddleware(t *testing.T) {
	tr := &trail{}
	r := skipRouter(tr)
	mustCompile(t, r)
	bg := context.Background()

	// Without EnableMiddlewareSkipping the skip set is ignored.
	serveCtx(SkipMiddleware(bg), t, r, "/a")
	if got := tr.take(); got != "global,csrf,auth,throttle:60,1" {
		t.Fatalf("not enabled: %s", got)
	}

	r.EnableMiddlewareSkipping()
	cases := []struct {
		target string
		skip   []string
		all    bool
		want   string
	}{
		{"/a", nil, true, ""},
		{"/a", []string{"auth"}, false, "global,csrf,throttle:60,1"},
		{"/a", []string{"web"}, false, "global,throttle:60,1"},
		{"/a", []string{"throttle", "global"}, false, "global,csrf,auth"},
		{"/a", []string{"GlobalStamp"}, false, "csrf,auth,throttle:60,1"},
		{"/a", []string{"throttle:60,1", "csrf"}, false, "global,auth"},
		{"/b", nil, true, ""},
		{"/b", []string{"auth"}, false, "global,inline"},
	}
	for _, c := range cases {
		ctx := SkipMiddleware(bg, c.skip...)
		for range 2 { // the second run uses the cached chains
			w := serveCtx(ctx, t, r, c.target)
			if w.Code != 200 {
				t.Fatalf("%s %v: status %d", c.target, c.skip, w.Code)
			}
			if got := tr.take(); got != c.want {
				t.Errorf("%s skip %v: ran %q, want %q", c.target, c.skip, got, c.want)
			}
		}
		if s := SkippedMiddleware(ctx); s.All() != c.all || (!c.all && len(s.Names()) == 0) {
			t.Errorf("skip set = %+v", s)
		}
	}
	// No skip set: the compiled chains run.
	serveCtx(bg, t, r, "/a")
	if got := tr.take(); got != "global,csrf,auth,throttle:60,1" {
		t.Errorf("normal request: %s", got)
	}
	// A 404 under a skip set still reaches the error handler.
	if w := serveCtx(SkipMiddleware(bg), t, r, "/missing"); w.Code != 404 {
		t.Errorf("missing = %d", w.Code)
	}
}

func TestSkipMiddlewareErrors(t *testing.T) {
	r := New()
	r.AliasMiddleware("bad", func([]string) http.Middleware { return nil })
	r.Get("/x", func(c *http.Ctx) error { return c.String(200, "x") }).Middleware("bad:1")
	r.Use("bad")
	if err := r.Compile(); err == nil {
		t.Fatal("a nil factory should fail to compile")
	}

	// Errors building a skip chain reach the error handler.
	r2 := New()
	calls := 0
	r2.AliasMiddleware("flaky", func([]string) http.Middleware {
		calls++
		if calls > 2 {
			return nil
		}
		return func(next http.Handler) http.Handler { return next }
	})
	r2.Use("flaky")
	r2.Get("/x", func(c *http.Ctx) error { return c.String(200, "x") }).Middleware("flaky")
	mustCompile(t, r2)
	r2.EnableMiddlewareSkipping()
	if w := serveCtx(SkipMiddleware(context.Background(), "other"), t, r2, "/x"); w.Code != 500 {
		t.Errorf("global chain error = %d", w.Code)
	}
	r3 := New()
	n := 0
	r3.AliasMiddleware("flaky", func([]string) http.Middleware {
		n++
		if n > 1 {
			return nil
		}
		return func(next http.Handler) http.Handler { return next }
	})
	r3.Get("/x", func(c *http.Ctx) error { return c.String(200, "x") }).Middleware("flaky")
	mustCompile(t, r3)
	r3.EnableMiddlewareSkipping()
	if w := serveCtx(SkipMiddleware(context.Background(), "other"), t, r3, "/x"); w.Code != 500 {
		t.Errorf("route chain error = %d", w.Code)
	}
}

func TestSkippingEnabledNoAllocsWithoutSkipSet(t *testing.T) {
	r := New()
	r.AliasMiddleware("m", Simple(func(next http.Handler) http.Handler { return next }))
	r.Get("/a", func(c *http.Ctx) error { return nil }).Middleware("m")
	mustCompile(t, r)
	r.EnableMiddlewareSkipping()
	req := httptest.NewRequest("GET", "/a", nil)
	w := &discard{h: stdhttp.Header{}}
	if n := testing.AllocsPerRun(100, func() { r.ServeHTTP(w, req) }); n != 0 {
		t.Errorf("allocs per request = %v", n)
	}
}

func BenchmarkMiddleware10Skipping(b *testing.B) {
	r := New()
	var entries []any
	for _, name := range []string{"m0", "m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8", "m9"} {
		r.AliasMiddleware(name, Simple(func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error { return next(c) }
		}))
		entries = append(entries, name)
	}
	r.Get("/users/{user}", noop).Middleware(entries...)
	r.EnableMiddlewareSkipping()
	benchRouter(b, r, "GET", "/users/1")
}
