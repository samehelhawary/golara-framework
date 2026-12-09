package middleware

import (
	stdhttp "net/http"
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

// testCORS mirrors the source framework's HandleCors integration test config.
func testCORS() CORSOptions {
	return CORSOptions{
		Paths:          []string{"api/*"},
		AllowedOrigins: []string{"http://localhost"},
		AllowedHeaders: []string{"X-Custom-1", "X-Custom-2"},
		AllowedMethods: []string{"GET", "POST"},
	}
}

func pong(c *http.Ctx) error { return c.String(200, "PONG") }

func corsCall(t *testing.T, o CORSOptions, method, path string, h http.Handler, headers ...string) *stdhttp.Response {
	t.Helper()
	m := must(HandleCORS(o))
	return run(t, m, h, req(method, "http://localhost/"+path, headers...)).Result()
}

func TestCORSPreflight(t *testing.T) {
	type tc struct {
		name    string
		mod     func(*CORSOptions)
		headers []string
		origin  string
		allowH  string
	}
	cases := []tc{
		{"no origin header", nil, []string{"Access-Control-Request-Method", "POST"}, "http://localhost", ""},
		{"origin allowed", nil, []string{"Origin", "http://localhost", "Access-Control-Request-Method", "POST"}, "http://localhost", ""},
		{"all origins", func(o *CORSOptions) { o.AllowedOrigins = []string{"*"} },
			[]string{"Origin", "http://laravel.com", "Access-Control-Request-Method", "POST"}, "*", ""},
		{"wildcard origin", func(o *CORSOptions) { o.AllowedOrigins = []string{"*.laravel.com"} },
			[]string{"Origin", "http://test.laravel.com", "Access-Control-Request-Method", "POST"}, "http://test.laravel.com", ""},
		{"nested subdomains", func(o *CORSOptions) { o.AllowedOrigins = []string{"*.laravel.com"} },
			[]string{"Origin", "http://api.service.test.laravel.com", "Access-Control-Request-Method", "POST"}, "http://api.service.test.laravel.com", ""},
		{"wildcard no match", func(o *CORSOptions) { o.AllowedOrigins = []string{"*.laravel.com"} },
			[]string{"Origin", "http://test.symfony.com", "Access-Control-Request-Method", "POST"}, "", ""},
		{"origin not allowed gets the single origin", nil,
			[]string{"Origin", "http://otherhost", "Access-Control-Request-Method", "POST"}, "http://localhost", ""},
		{"headers allowed", nil,
			[]string{"Origin", "http://localhost", "Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "x-custom-1, x-custom-2"},
			"http://localhost", "x-custom-1, x-custom-2"},
		{"headers wildcard echoes request", func(o *CORSOptions) { o.AllowedHeaders = []string{"*"} },
			[]string{"Origin", "http://localhost", "Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "x-custom-3"},
			"http://localhost", "x-custom-3"},
		{"headers not allowed lists the allowed ones", nil,
			[]string{"Origin", "http://localhost", "Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "x-custom-3"},
			"http://localhost", "x-custom-1, x-custom-2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := testCORS()
			if c.mod != nil {
				c.mod(&o)
			}
			called := false
			res := corsCall(t, o, "OPTIONS", "api/ping", func(*http.Ctx) error { called = true; return nil }, c.headers...)
			if called {
				t.Error("preflight reached the handler")
			}
			if c.origin != "" && res.StatusCode != 204 {
				t.Errorf("status = %d", res.StatusCode)
			}
			if got := res.Header.Get("Access-Control-Allow-Origin"); got != c.origin {
				t.Errorf("ACAO = %q, want %q", got, c.origin)
			}
			if c.allowH != "" {
				if got := res.Header.Get("Access-Control-Allow-Headers"); got != c.allowH {
					t.Errorf("ACAH = %q, want %q", got, c.allowH)
				}
			}
		})
	}
}

func TestCORSPreflightDetails(t *testing.T) {
	o := testCORS()
	o.MaxAge = 600
	o.SupportsCredentials = true
	res := corsCall(t, o, "OPTIONS", "api/pang", ok, "Origin", "http://localhost", "Access-Control-Request-Method", "PUT")
	want := map[string]string{
		"Access-Control-Allow-Origin":      "http://localhost",
		"Access-Control-Allow-Methods":     "GET, POST",
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Max-Age":           "600",
		"Vary":                             "Access-Control-Request-Method",
	}
	for k, v := range want {
		if got := res.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}

	o = DefaultCORSOptions()
	res = corsCall(t, o, "OPTIONS", "api/x", ok, "Origin", "http://a.test", "Access-Control-Request-Method", "delete")
	if res.Header.Get("Access-Control-Allow-Methods") != "DELETE" || res.Header.Get("Access-Control-Max-Age") != "0" {
		t.Errorf("wildcard methods: %v", res.Header)
	}
	if res.Header.Get("Access-Control-Allow-Headers") != "" {
		t.Error("no requested headers should send no allow-headers")
	}
	if got := res.Header.Values("Vary"); len(got) != 1 || got[0] != "Access-Control-Request-Method, Access-Control-Request-Headers" {
		t.Errorf("Vary = %q", got)
	}

	// Credentials with "*" origins echo the origin instead of "*".
	o.SupportsCredentials = true
	res = corsCall(t, o, "OPTIONS", "api/x", ok, "Origin", "http://a.test", "Access-Control-Request-Method", "GET")
	if res.Header.Get("Access-Control-Allow-Origin") != "http://a.test" {
		t.Errorf("credentials + *: %q", res.Header.Get("Access-Control-Allow-Origin"))
	}
	if res.Header.Get("Vary") == "" {
		t.Error("echoed origin must vary on Origin")
	}
}

func TestCORSActualRequests(t *testing.T) {
	o := testCORS()
	// web/ping is outside the CORS paths: no CORS headers at all.
	res := corsCall(t, o, "POST", "web/ping", pong, "Origin", "http://localhost", "Access-Control-Request-Method", "POST")
	if res.StatusCode != 200 || res.Header.Get("Access-Control-Allow-Origin") != "" || res.Header.Get("Access-Control-Allow-Methods") != "" {
		t.Errorf("web route: %d %v", res.StatusCode, res.Header)
	}
	res = corsCall(t, o, "POST", "api/ping", pong, "Origin", "http://localhost", "Access-Control-Request-Headers", "x-custom-3")
	if res.StatusCode != 200 || res.Header.Get("Access-Control-Allow-Headers") != "" || res.Header.Get("Access-Control-Allow-Origin") != "http://localhost" {
		t.Errorf("api route: %d %v", res.StatusCode, res.Header)
	}
	// Errors rendered after the middleware still carry the headers.
	res = corsCall(t, o, "POST", "api/error", func(*http.Ctx) error { return errors.HTTP(500) }, "Origin", "http://localhost")
	if res.StatusCode != 500 || res.Header.Get("Access-Control-Allow-Origin") != "http://localhost" {
		t.Errorf("error: %d %v", res.StatusCode, res.Header)
	}

	o.ExposedHeaders = []string{"X-Total", "X-Page"}
	o.SupportsCredentials = true
	o.AllowedOrigins = []string{"http://a.test", "http://b.test"}
	o.AllowedOriginsPatterns = []string{`^https://.*\.example\.org$`}
	h := func(c *http.Ctx) error {
		c.SetHeader("Vary", "Accept")
		return c.String(200, "x")
	}
	res = corsCall(t, o, "GET", "api/list", h, "Origin", "https://cdn.example.org")
	want := map[string]string{
		"Access-Control-Allow-Origin":      "https://cdn.example.org",
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Expose-Headers":    "X-Total, X-Page",
		"Vary":                             "Accept, Origin",
	}
	for k, v := range want {
		if got := res.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	res = corsCall(t, o, "GET", "api/list", h, "Origin", "http://evil.test")
	if res.Header.Get("Access-Control-Allow-Origin") != "" || res.Header.Get("Access-Control-Expose-Headers") != "" {
		t.Errorf("disallowed origin got headers: %v", res.Header)
	}
	// A plain OPTIONS request (no request method) reaches the handler and varies.
	res = corsCall(t, o, "OPTIONS", "api/list", ok, "Origin", "http://b.test")
	if res.StatusCode != 200 || res.Header.Get("Vary") != "Access-Control-Request-Method, Origin" {
		t.Errorf("plain OPTIONS: %d %q", res.StatusCode, res.Header.Get("Vary"))
	}
}

func TestCORSPathsByHostAndSkip(t *testing.T) {
	o := DefaultCORSOptions()
	o.PathsByHost = map[string][]string{"API.test": {"*"}}
	o.Skip = []func(*http.Ctx) bool{func(c *http.Ctx) bool { return c.Header("X-Skip") != "" }}
	m := must(HandleCORS(o))
	res := run(t, m, ok, req("GET", "http://api.test/anything", "Origin", "http://x")).Result()
	if res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Error("host-specific paths not used")
	}
	res = run(t, m, ok, req("GET", "http://other.test/anything", "Origin", "http://x")).Result()
	if res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("default paths should not match /anything")
	}
	res = run(t, m, ok, req("GET", "http://api.test/anything", "Origin", "http://x", "X-Skip", "1")).Result()
	if res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("skip callback ignored")
	}
	if _, err := HandleCORS(CORSOptions{AllowedOriginsPatterns: []string{"("}}); err == nil {
		t.Error("bad pattern accepted")
	}
}

func BenchmarkCORSSimple(b *testing.B) {
	m := must(HandleCORS(DefaultCORSOptions()))
	h := m(func(c *http.Ctx) error { return c.NoContent(200) })
	r := req("GET", "http://localhost/api/ping", "Origin", "http://localhost")
	w := &discard{h: stdhttp.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		c := http.AcquireCtx(w, r)
		_ = h(c)
		http.ReleaseCtx(c)
	}
}

type discard struct{ h stdhttp.Header }

func (d *discard) Header() stdhttp.Header      { return d.h }
func (d *discard) Write(b []byte) (int, error) { return len(b), nil }
func (d *discard) WriteHeader(int)             {}
