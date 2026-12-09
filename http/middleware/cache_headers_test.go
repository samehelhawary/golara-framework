package middleware

import (
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func serveCache(t *testing.T, spec string, h http.Handler, mutate func(r *stdhttp.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", "/", nil)
	if mutate != nil {
		mutate(r)
	}
	w := httptest.NewRecorder()
	http.StdHandler(SetCacheHeaders(spec)(h), nil).ServeHTTP(w, r)
	return w
}

func TestSetCacheHeaders(t *testing.T) {
	// Source: CacheTest (Illuminate\Tests\Http\Middleware\CacheTest)
	hello := func(c *http.Ctx) error { return c.String(200, "Hello Laravel") }

	t.Run("directives", func(t *testing.T) {
		w := serveCache(t, "public;max_age=100;s_maxage=200;no_transform", hello, nil)
		cc := w.Header().Get("Cache-Control")
		for _, want := range []string{"public", "max-age=100", "s-maxage=200", "no-transform"} {
			if !strings.Contains(cc, want) {
				t.Errorf("Cache-Control %q missing %q", cc, want)
			}
		}
		if w.Body.String() != "Hello Laravel" {
			t.Errorf("body = %q", w.Body.String())
		}
	})

	t.Run("etag and not modified", func(t *testing.T) {
		w := serveCache(t, "etag", hello, nil)
		etag := w.Header().Get("ETag")
		if etag == "" || !strings.HasPrefix(etag, `"`) {
			t.Fatalf("ETag = %q", etag)
		}
		w2 := serveCache(t, "etag", hello, func(r *stdhttp.Request) { r.Header.Set("If-None-Match", etag) })
		if w2.Code != 304 || w2.Body.Len() != 0 {
			t.Errorf("revalidation got %d with %d body bytes", w2.Code, w2.Body.Len())
		}
		w3 := serveCache(t, "etag", hello, func(r *stdhttp.Request) { r.Header.Set("If-None-Match", `"other"`) })
		if w3.Code != 200 {
			t.Errorf("mismatched ETag got %d", w3.Code)
		}
	})

	t.Run("explicit etag and last modified", func(t *testing.T) {
		w := serveCache(t, "etag=abc;last_modified=1000000000", hello, nil)
		if w.Header().Get("ETag") != `"abc"` || !strings.Contains(w.Header().Get("Last-Modified"), "2001") {
			t.Errorf("headers = %v", w.Header())
		}
		w2 := serveCache(t, "last_modified=1000000000", hello, func(r *stdhttp.Request) {
			r.Header.Set("If-Modified-Since", "Sun, 09 Sep 2001 01:46:40 GMT")
		})
		if w2.Code != 304 {
			t.Errorf("If-Modified-Since got %d", w2.Code)
		}
	})

	t.Run("skips non-cacheable", func(t *testing.T) {
		post := httptest.NewRequest("POST", "/", nil)
		w := httptest.NewRecorder()
		http.StdHandler(SetCacheHeaders("public;max_age=1")(hello), nil).ServeHTTP(w, post)
		if w.Header().Get("Cache-Control") != "" {
			t.Errorf("POST got Cache-Control %q", w.Header().Get("Cache-Control"))
		}
		fail := serveCache(t, "public;max_age=1;etag", func(c *http.Ctx) error { return c.String(500, "boom") }, nil)
		if fail.Code != 500 || fail.Header().Get("ETag") != "" || fail.Body.String() != "boom" {
			t.Errorf("error response: %d %v %q", fail.Code, fail.Header(), fail.Body.String())
		}
		empty := serveCache(t, "public;max_age=1", func(c *http.Ctx) error { return c.NoContent(204) }, nil)
		if empty.Header().Get("Cache-Control") != "" {
			t.Errorf("empty body got Cache-Control %q", empty.Header().Get("Cache-Control"))
		}
	})

	t.Run("factory", func(t *testing.T) {
		mw := CacheHeadersFactory()([]string{"public;max_age=5"})
		w := httptest.NewRecorder()
		http.StdHandler(mw(hello), nil).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if !strings.Contains(w.Header().Get("Cache-Control"), "max-age=5") {
			t.Errorf("factory Cache-Control = %q", w.Header().Get("Cache-Control"))
		}
	})
}
