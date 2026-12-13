package routing

import (
	stdhttp "net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func noop(*http.Ctx) error { return nil }

// discard is a ResponseWriter that keeps nothing, so benchmarks measure the
// router rather than the recorder.
type discard struct{ h stdhttp.Header }

func (d *discard) Header() stdhttp.Header          { return d.h }
func (*discard) Write(p []byte) (int, error)       { return len(p), nil }
func (*discard) WriteHeader(int)                   {}
func (*discard) WriteString(s string) (int, error) { return len(s), nil }

func benchRouter(b *testing.B, r *Router, method, path string) {
	b.Helper()
	if err := r.Compile(); err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest(method, path, nil)
	w := &discard{h: stdhttp.Header{}}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		r.ServeHTTP(w, req)
	}
}

func BenchmarkRouterStatic(b *testing.B) {
	r := New()
	r.Get("/", noop)
	r.Get("/about/team", noop)
	r.Get("/users/{user}", noop)
	benchRouter(b, r, "GET", "/about/team")
}

func BenchmarkRouterParam(b *testing.B) {
	r := New()
	r.Get("/users/{user}/posts/{post}", noop)
	benchRouter(b, r, "GET", "/users/42/posts/7")
}

// BenchmarkRouter300 matches the last of 300 routes, resource-style.
func BenchmarkRouter300(b *testing.B) {
	r := New()
	for i := range 50 {
		name := "res" + strconv.Itoa(i)
		r.Resource(name, fullController{}).Except("create", "edit")
		r.Get(name+"/{id}/extra/{x}", noop)
	}
	if n := len(r.Routes()); n != 300 {
		b.Fatalf("routes = %d", n)
	}
	benchRouter(b, r, "PUT", "/res49/123")
}

func BenchmarkMiddleware10(b *testing.B) {
	r := New()
	var entries []any
	for i := range 10 {
		name := "m" + strconv.Itoa(i)
		r.AliasMiddleware(name, Simple(func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error { return next(c) }
		}))
		entries = append(entries, name)
	}
	r.Get("/users/{user}", noop).Middleware(entries...)
	benchRouter(b, r, "GET", "/users/1")
}

func TestRouter300NoAllocs(t *testing.T) {
	r := New()
	for i := range 50 {
		name := "res" + strconv.Itoa(i)
		r.Resource(name, fullController{}).Except("create", "edit")
		r.Get(name+"/{id}/extra/{x}", noop)
	}
	mustCompile(t, r)
	req := httptest.NewRequest("PUT", "/res49/123", nil)
	w := &discard{h: stdhttp.Header{}}
	if n := testing.AllocsPerRun(100, func() { r.ServeHTTP(w, req) }); n != 0 {
		t.Errorf("allocs per request = %v", n)
	}
}

func FuzzRouterMatch(f *testing.F) {
	for _, s := range []string{"/", "/users/1", "/users/1/posts/2", "/files/a/b/c", "/img/1.png", "//", "/users//", "/%zz", "/ü/é"} {
		f.Add(s)
	}
	r := New()
	r.Get("/", noop)
	r.Get("users/{user}", noop).WhereNumber("user")
	r.Get("users/{user}/posts/{post?}", noop)
	r.Get("users/create", noop)
	r.Get("img/{id}.{ext}", noop)
	r.Get("files/{path}", noop).Where("path", ".*")
	r.Post("users", noop)
	r.Fallback(noop)
	if err := r.Compile(); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, path string) {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		req, err := stdhttp.NewRequest("GET", "http://x"+path, nil)
		if err != nil {
			return
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req) // must not panic
		// Every GET is caught by the fallback.
		if w.Code != 200 {
			t.Errorf("%q = %d", path, w.Code)
		}
	})
}

// BenchmarkErrorStacks serves a request that succeeds with error stacks off
// (production) and on (app.debug): recording where handlers return errors
// must not add allocations to the success path.
func BenchmarkErrorStacks(b *testing.B) {
	for _, on := range []bool{false, true} {
		b.Run("on="+strconv.FormatBool(on), func(b *testing.B) {
			r := New(WithErrorStacks(on))
			r.Middleware(passThrough).Get("/users/{user}", noop)
			benchRouter(b, r, "GET", "/users/42")
		})
	}
}
