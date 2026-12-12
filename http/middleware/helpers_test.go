package middleware

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

type route struct{ uri, domain string }

func (r route) Name() string          { return "" }
func (r route) URI() string           { return r.uri }
func (r route) Methods() []string     { return []string{"GET"} }
func (r route) DomainPattern() string { return r.domain }

var epoch = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func ok(c *http.Ctx) error { return c.String(200, "OK") }

// run passes r through m to h the way the kernel does, and records the
// response.
func run(t testing.TB, m http.Middleware, h http.Handler, r *stdhttp.Request, setup ...func(c *http.Ctx)) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	c := httpKit.Acquire(rec, r)
	defer httpKit.Release(c)
	httpKit.SetRoute(c, route{uri: r.URL.Path})
	for _, s := range setup {
		s(c)
	}
	if err := m(h)(c); err != nil && !c.W.Written() {
		http.WriteError(c, err)
	}
	httpKit.Finish(c)
	return rec
}

func req(method, target string, headers ...string) *stdhttp.Request {
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	return r
}

func withClock(r *stdhttp.Request, f *chrono.Fake) *stdhttp.Request {
	return r.WithContext(chrono.WithClock(context.Background(), f))
}

func must(m http.Middleware, err error) http.Middleware {
	if err != nil {
		panic(err)
	}
	return m
}

func TestAddVary(t *testing.T) {
	h := stdhttp.Header{}
	addVary(h, "Origin")
	addVary(h, "origin")
	h.Add("Vary", "Accept")
	addVary(h, "Precognition")
	if got := h.Get("Vary"); got != "Origin, Accept, Precognition" {
		t.Errorf("Vary = %q", got)
	}
}

func TestMatchesPath(t *testing.T) {
	r := req("GET", "http://example.com/api/users?x=1")
	c := httpKit.Acquire(httptest.NewRecorder(), r)
	defer httpKit.Release(c)
	cases := map[string]bool{
		"api/*": true, "/api/*/": true, "web/*": false, "/": false,
		"http://example.com/api/*": true, "*users?x=1": true, "https://*": false,
	}
	for p, want := range cases {
		if got := matchesPath(c, normalizePaths([]string{p})); got != want {
			t.Errorf("%q: got %v", p, got)
		}
	}
	if matchesPath(c, nil) {
		t.Error("no patterns matched")
	}
}
