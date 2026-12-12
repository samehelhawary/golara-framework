package routing

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/omap"
)

// ctxFor returns a Ctx for a request to target, released at test end.
func ctxFor(t testing.TB, method, target string) *http.Ctx {
	t.Helper()
	c := httpKit.Acquire(httptest.NewRecorder(), httptest.NewRequest(method, target, nil))
	t.Cleanup(func() { httpKit.Release(c) })
	return c
}

func eq(t *testing.T, want, got string) {
	t.Helper()
	if want != got {
		t.Errorf("\nwant %q\n got %q", want, got)
	}
}

func must(t *testing.T) func(string, error) string {
	return func(s string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return s
	}
}

func TestURLBasicGeneration(t *testing.T) {
	u := NewURLGenerator(nil).For(ctxFor(t, "GET", "http://www.foo.com/"))
	eq(t, "http://www.foo.com/foo/bar", u.To("foo/bar"))
	eq(t, "https://www.foo.com/foo/bar", u.Secure("foo/bar"))
	eq(t, "https://www.foo.com/foo/bar/baz/boom", u.Secure("foo/bar", "baz", "boom"))
	eq(t, "https://www.foo.com/foo/bar/baz?foo=bar", u.Secure("foo/bar?foo=bar", "baz"))
	eq(t, "http://example.com/x", u.To("http://example.com/x"))
	eq(t, "#top", u.To("#top"))
	eq(t, "mailto:a@b.c", u.To("mailto:a@b.c"))

	u = NewURLGenerator(nil).For(ctxFor(t, "GET", "https://www.foo.com/"))
	eq(t, "https://www.foo.com/foo/bar", u.To("foo/bar"))
}

func TestURLQueryGeneration(t *testing.T) {
	u := NewURLGenerator(nil).For(ctxFor(t, "GET", "http://www.foo.com/"))
	eq(t, "http://www.foo.com/foo/bar", u.Query("foo/bar", nil))
	eq(t, "http://www.foo.com/foo/bar?baz=boom", u.Query("foo/bar", map[string]any{"baz": "boom"}))
	eq(t, "http://www.foo.com/foo/bar?baz=zee&zal=bee", u.Query("foo/bar?baz=boom&zal=bee", map[string]any{"baz": "zee"}))
	eq(t, "http://www.foo.com/foo/bar?zal=bee", u.Query("foo/bar?baz=boom&zal=bee", map[string]any{"baz": nil}))
	eq(t, "http://www.foo.com/foo/bar?baz=boom", u.Query("foo/bar?baz=boom", map[string]any{"nonexist": nil}))
	eq(t, "http://www.foo.com/foo/bar", u.Query("foo/bar?baz=boom", map[string]any{"baz": nil}))
	eq(t, "http://www.foo.com/foo/bar/baz?foo=bar&zal=bee", u.Query("foo/bar?foo=bar", map[string]any{"zal": "bee"}, "baz"))
	eq(t, "http://www.foo.com/foo/bar?baz%5B0%5D=boom&baz%5B1%5D=bam", u.Query("foo/bar", map[string]any{"baz": []string{"boom", "bam"}}))
}

func TestURLAssetGeneration(t *testing.T) {
	u := NewURLGenerator(nil).For(ctxFor(t, "GET", "http://www.foo.com/"))
	eq(t, "http://www.foo.com/foo/bar", u.Asset("foo/bar"))
	eq(t, "https://www.foo.com/foo/bar", u.SecureAsset("foo/bar"))
	eq(t, "https://cdn.x/a.js", u.Asset("https://cdn.x/a.js"))

	u = NewURLGenerator(nil, WithAssetURL("https://cdn.example.com/")).For(nil)
	eq(t, "https://cdn.example.com/foo/bar", u.Asset("/foo/bar"))
}

func TestURLForcedRootAndScheme(t *testing.T) {
	u := NewURLGenerator(nil, WithRootURL("http://www.bar.com")).For(ctxFor(t, "GET", "http://www.foo.com/"))
	eq(t, "http://www.bar.com/foo/bar", u.To("foo/bar"))

	u = NewURLGenerator(nil, WithScheme("https")).For(ctxFor(t, "GET", "http://www.foo.com/"))
	eq(t, "https://www.foo.com/foo/bar", u.To("foo/bar"))

	u = NewURLGenerator(nil).For(nil)
	eq(t, "http://localhost/foo", u.To("foo"))
	u = NewURLGenerator(nil, WithRootURL("https://app.test/")).For(nil)
	eq(t, "https://app.test/foo", u.To("foo"))
}

func TestURLHostAndPathFormatting(t *testing.T) {
	r := New()
	r.Get("/foo/bar", noop).As("plain")
	g := NewURLGenerator(r,
		WithHostFormatter(func(root string, rt *Route) string {
			if rt != nil && rt.Name() == "plain" {
				return strings.Replace(root, "www.foo.com", "www.bar.com", 1)
			}
			return root
		}),
		WithPathFormatter(func(path string, _ *Route) string { return "/something" + path }),
	)
	u := g.For(ctxFor(t, "GET", "http://www.foo.com/"))
	eq(t, "http://www.foo.com/something/foo/bar", u.To("foo/bar"))
	eq(t, "http://www.bar.com/something/foo/bar", must(t)(u.Route("plain")))
	eq(t, "/something/foo/bar", must(t)(u.RoutePath("plain")))
}

// routeModel is a value that stands in for a route parameter.
type routeModel struct{ key, slug string }

func (m routeModel) RouteKey() string { return m.key }

func (m routeModel) RouteField(field string) string {
	if field == "slug" {
		return m.slug
	}
	return m.key
}

func TestURLBasicRouteGeneration(t *testing.T) {
	r := New()
	r.Get("/", noop).As("plain")
	r.Get("foo/bar", noop).As("foo")
	r.Get("foo/bar/{baz}/breeze/{boom}", noop).As("bar")
	r.Get("foo/bar/{baz}", noop).As("foobar")
	r.Get("foo/bar/{baz?}", noop).As("optional")
	r.Get("foo/bar/åαф/{baz}", noop).As("foobarbaz")
	r.Get("foo/bar#derp", noop).As("fragment")
	r.Get("foo", noop).As("defaults").Domain("{locale}.example.com")
	g := NewURLGenerator(r)
	g.Defaults(map[string]string{"locale": "en"})
	u := g.For(ctxFor(t, "GET", "http://www.foo.com/"))
	m := must(t)

	eq(t, "/", m(u.RoutePath("plain")))
	eq(t, "/?foo=bar", m(u.RoutePath("plain", KV{"foo", "bar"})))
	eq(t, "http://www.foo.com/foo/bar", m(u.Route("foo")))
	eq(t, "/foo/bar", m(u.RoutePath("foo")))
	eq(t, "/foo/bar?foo=bar", m(u.RoutePath("foo", KV{"foo", "bar"})))
	eq(t, "http://www.foo.com/foo/bar/taylor/breeze/otwell?fly=wall", m(u.Route("bar", "taylor", "otwell", KV{"fly", "wall"})))
	eq(t, "http://www.foo.com/foo/bar/otwell/breeze/taylor?fly=wall", m(u.Route("bar", KV{"boom", "taylor"}, KV{"baz", "otwell"}, KV{"fly", "wall"})))
	eq(t, "http://www.foo.com/foo/bar/0", m(u.Route("foobar", 0)))
	eq(t, "http://www.foo.com/foo/bar/2", m(u.Route("foobar", 2)))
	eq(t, "http://www.foo.com/foo/bar/taylor", m(u.Route("foobar", "taylor")))
	eq(t, "/foo/bar/taylor/breeze/otwell?fly=wall", m(u.RoutePath("bar", "taylor", "otwell", KV{"fly", "wall"})))
	eq(t, "http://www.foo.com/foo/bar/taylor/breeze/otwell?wall&woz", m(u.Route("bar", "wall", "woz", KV{"boom", "otwell"}, KV{"baz", "taylor"})))
	eq(t, "http://www.foo.com/foo/bar/taylor/breeze/otwell?wall&woz", m(u.Route("bar", "taylor", "otwell", "wall", "woz")))
	eq(t, "http://www.foo.com/foo/bar", m(u.Route("optional")))
	eq(t, "http://www.foo.com/foo/bar", m(u.Route("optional", KV{"baz", nil})))
	eq(t, "http://www.foo.com/foo/bar", m(u.Route("optional", KV{"baz", ""})))
	eq(t, "http://www.foo.com/foo/bar/0", m(u.Route("optional", KV{"baz", 0})))
	eq(t, "http://www.foo.com/foo/bar/taylor", m(u.Route("optional", "taylor")))
	eq(t, "http://www.foo.com/foo/bar/taylor", m(u.Route("optional", []any{"taylor"})))
	eq(t, "http://www.foo.com/foo/bar/taylor?breeze", m(u.Route("optional", "taylor", "breeze")))
	eq(t, "http://www.foo.com/foo/bar/taylor?wall=woz", m(u.Route("optional", KV{"wall", "woz"}, "taylor")))
	eq(t, "http://www.foo.com/foo/bar/taylor?wall=woz&breeze", m(u.Route("optional", KV{"wall", "woz"}, "breeze", KV{"baz", "taylor"})))
	eq(t, "http://www.foo.com/foo/bar?wall=woz", m(u.Route("optional", KV{"wall", "woz"})))
	eq(t, "http://www.foo.com/foo/bar/%C3%A5%CE%B1%D1%84/%C3%A5%CE%B1%D1%84", m(u.Route("foobarbaz", KV{"baz", "åαф"})))
	eq(t, "/foo/bar#derp", m(u.RoutePath("fragment")))
	eq(t, "/foo/bar?foo=bar#derp", m(u.RoutePath("fragment", KV{"foo", "bar"})))
	eq(t, "/foo/bar?baz=%C3%A5%CE%B1%D1%84#derp", m(u.RoutePath("fragment", KV{"baz", "åαф"})))
	eq(t, "http://en.example.com/foo", m(u.Route("defaults")))

	// Maps and ordered maps are accepted as named parameters.
	eq(t, "http://www.foo.com/foo/bar/a/breeze/b?x=1", m(u.Route("bar", map[string]any{"baz": "a", "boom": "b", "x": 1})))
	eq(t, "http://www.foo.com/foo/bar/a/breeze/b?z=1&x=2", m(u.Route("bar", map[string]string{"baz": "a", "boom": "b"}, omap.Of(omap.P[string, any]("z", 1), omap.P[string, any]("x", 2)))))
	eq(t, "http://www.foo.com/foo/bar/x", m(u.Route("foobar", []string{"x"})))
}

func TestURLRoutableValues(t *testing.T) {
	r := New()
	r.Get("foo/{bar}", noop).As("routable")
	r.Get("foo/{bar:slug}", noop).As("routable-slug")
	r.Get("foo/{one}/{two:slug}", noop).As("two")
	u := NewURLGenerator(r).For(ctxFor(t, "GET", "http://www.foo.com/"))
	m := must(t)
	model := routeModel{key: "routable", slug: "test-slug"}

	eq(t, "/foo/routable", m(u.RoutePath("routable", model)))
	eq(t, "/foo/routable", m(u.RoutePath("routable", KV{"bar", model})))
	eq(t, "/foo/test-slug", m(u.RoutePath("routable-slug", KV{"bar", model})))
	eq(t, "/foo/test-slug", m(u.RoutePath("routable-slug", model)))
	eq(t, "/foo/routable?foo=routable", m(u.RoutePath("routable", model, KV{"foo", model})))
	eq(t, "/foo/routable/test-slug", m(u.RoutePath("two", model, model)))
}

func TestURLRoutesWithDomains(t *testing.T) {
	r := New()
	r.Get("foo/bar", noop).As("foo").Domain("sub.foo.com")
	r.Get("foo/bar/{baz}", noop).As("bar").Domain("sub.{foo}.com")
	r.Get("foo/bar", noop).As("http").Domain("http://sub.foo.com")
	g := NewURLGenerator(r)
	m := must(t)

	u := g.For(ctxFor(t, "GET", "http://www.foo.com/"))
	eq(t, "http://sub.foo.com/foo/bar", m(u.Route("foo")))
	eq(t, "http://sub.taylor.com/foo/bar/otwell", m(u.Route("bar", "taylor", "otwell")))
	eq(t, "/foo/bar/otwell", m(u.RoutePath("bar", "taylor", "otwell")))
	eq(t, "http://sub.foo.com/foo/bar", m(u.Route("http")))

	u = g.For(ctxFor(t, "GET", "http://www.foo.com:8080/"))
	eq(t, "http://sub.foo.com:8080/foo/bar", m(u.Route("foo")))
	eq(t, "http://sub.taylor.com:8080/foo/bar/otwell", m(u.Route("bar", "taylor", "otwell")))

	u = g.For(ctxFor(t, "GET", "https://foo.com/"))
	eq(t, "https://sub.foo.com/foo/bar", m(u.Route("foo")))
	eq(t, "https://sub.foo.com/foo/bar", m(u.Route("http")))

	u = NewURLGenerator(r, WithRootURL("https://app.test:8443")).For(nil)
	eq(t, "https://sub.foo.com:8443/foo/bar", m(u.Route("foo")))
}

func TestURLMissingParameters(t *testing.T) {
	r := New()
	r.Get("foo/{one}/{two}/{three}/{four?}", noop).As("foo")
	r.Get("bar/{one}/{two?}/{three?}", noop).As("bar")
	u := NewURLGenerator(r).For(ctxFor(t, "GET", "http://www.foo.com:8080/"))

	for _, params := range [][]any{
		{KV{"test", 123}},
		{KV{"one", nil}, KV{"test", 123}},
		{KV{"one", ""}, KV{"test", 123}},
	} {
		_, err := u.Route("bar", params...)
		var ge *URLGenerationError
		if !errors.As(err, &ge) {
			t.Errorf("%v: want URLGenerationError, got %v", params, err)
		}
	}

	cases := []struct {
		params []any
		msg    string
	}{
		{nil, "Missing required parameters for [Route: foo] [URI: foo/{one}/{two}/{three}/{four?}] [Missing parameters: one, two, three]."},
		{[]any{KV{"one", "123"}}, "Missing required parameters for [Route: foo] [URI: foo/{one}/{two}/{three}/{four?}] [Missing parameters: two, three]."},
		{[]any{KV{"two", "123"}}, "Missing required parameters for [Route: foo] [URI: foo/{one}/{two}/{three}/{four?}] [Missing parameters: one, three]."},
		{[]any{KV{"three", "123"}}, "Missing required parameters for [Route: foo] [URI: foo/{one}/{two}/{three}/{four?}] [Missing parameters: one, two]."},
		{[]any{KV{"one", "123"}, KV{"two", "123"}}, "Missing required parameter for [Route: foo] [URI: foo/{one}/{two}/{three}/{four?}] [Missing parameter: three]."},
		{[]any{KV{"one", "123"}, KV{"three", "123"}}, "Missing required parameter for [Route: foo] [URI: foo/{one}/{two}/{three}/{four?}] [Missing parameter: two]."},
		{[]any{KV{"two", "123"}, KV{"three", "123"}}, "Missing required parameter for [Route: foo] [URI: foo/{one}/{two}/{three}/{four?}] [Missing parameter: one]."},
	}
	for _, tc := range cases {
		_, err := u.Route("foo", tc.params...)
		if err == nil || err.Error() != tc.msg {
			t.Errorf("%v:\nwant %s\n got %v", tc.params, tc.msg, err)
		}
	}
}

func TestURLRouteNotDefined(t *testing.T) {
	u := NewURLGenerator(New()).For(nil)
	_, err := u.Route("not_exists_route")
	if err == nil || err.Error() != "Route [not_exists_route] not defined." {
		t.Fatalf("got %v", err)
	}
	var rnf *RouteNotFoundError
	if !errors.As(err, &rnf) {
		t.Fatal("want RouteNotFoundError")
	}
	if _, err := NewURLGenerator(nil).For(nil).Route("x"); err == nil {
		t.Fatal("generator without router must not find routes")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("MustRoute should panic")
		}
	}()
	u.MustRoute("nope")
}

func TestURLMissingNamedRouteResolver(t *testing.T) {
	g := NewURLGenerator(New(), WithMissingRouteResolver(func(name string, _ []any, absolute bool) (string, bool) {
		if name == "foo" {
			if absolute {
				return "test-url", true
			}
			return "test-url-relative", true
		}
		return "", false
	}))
	u := g.For(nil)
	eq(t, "test-url", must(t)(u.Route("foo")))
	eq(t, "test-url-relative", must(t)(u.RoutePath("foo")))
	if _, err := u.Route("bar"); err == nil {
		t.Fatal("want error")
	}
}

func TestURLPercentAndEncodedParameters(t *testing.T) {
	r := New()
	r.Get("foo/{bar}", noop).As("foo")
	r.Get("foo/bar/{baz}", noop).As("encoded")
	u := NewURLGenerator(r).For(ctxFor(t, "GET", "http://www.foo.com/"))
	m := must(t)

	eq(t, "http://www.foo.com/foo/%2566oo", m(u.Route("foo", KV{"bar", "%66oo"})))
	eq(t, "http://www.foo.com/foo/100%25", m(u.Route("foo", KV{"bar", "100%"})))
	eq(t, "http://www.foo.com/foo/bar", m(u.Route("foo", KV{"bar", "bar"})))
	eq(t, "http://www.foo.com/foo/1", m(u.Route("foo", KV{"bar", 1})))
	eq(t, "http://www.foo.com/foo/foo%20bar", m(u.Route("foo", KV{"bar", Encoded("foo%20bar")})))
	eq(t, "http://www.foo.com/foo/%66oo", m(u.Route("foo", KV{"bar", Encoded("%66oo")})))
	eq(t, "http://www.foo.com/foo/foo%2520bar", m(u.Route("foo", KV{"bar", "foo%20bar"})))
	eq(t, "/foo/a%3Fb%23c", m(u.RoutePath("foo", KV{"bar", "a?b#c"})))
	eq(t, "/foo/bar/a%20b", m(u.RoutePath("encoded", "a b")))
	eq(t, "/foo/bar/a/b", m(u.RoutePath("encoded", "a/b")))
}

func TestURLNumericQueryParametersAreEncoded(t *testing.T) {
	r := New()
	r.Get("foo", noop).As("foo")
	u := NewURLGenerator(r).For(ctxFor(t, "GET", "http://www.foo.com/"))
	m := must(t)
	eq(t, "/foo?c=d&a%20b", m(u.RoutePath("foo", "a b", KV{"c", "d"})))
	eq(t, "http://www.foo.com/foo?a=1&expires%3D", m(u.Route("foo", KV{"a", 1}, "expires=")))
	eq(t, "http://www.foo.com/foo?q=000001", m(u.Route("foo", Encoded("q=000001"))))
	eq(t, "http://www.foo.com/foo?a=1&q=000001", m(u.Route("foo", KV{"a", 1}, Encoded("q=000001"))))
	eq(t, "http://www.foo.com/foo?foo%20bar", m(u.Route("foo", Encoded("foo%20bar"))))
	eq(t, "http://www.foo.com/foo?q%3D000001", m(u.Route("foo", "q=000001")))

	u = NewURLGenerator(r, WithKeys("secret")).For(ctxFor(t, "GET", "http://www.foo.com/"))
	signed := m(u.TemporarySignedRoute("foo", time.Now().Add(time.Minute), "expires="))
	c := ctxFor(t, "GET", signed)
	if c.Query("expires") == "" || u.g.VerifySignature(c) != nil {
		t.Fatalf("signed URL with an expires= positional parameter: %s", signed)
	}
}

func TestURLDefaults(t *testing.T) {
	r := New()
	r.Get("{locale}/foo/{post:slug}", noop).As("posts")
	r.Get("{locale}/bar/{one?}", noop).As("opt")
	g := NewURLGenerator(r)
	g.Defaults(map[string]string{"locale": "en"})
	c := ctxFor(t, "GET", "http://www.foo.com/")
	u := g.For(c)
	m := must(t)

	eq(t, "/en/foo/hello", m(u.RoutePath("posts", "hello")))
	eq(t, "/de/foo/hello", m(u.RoutePath("posts", "de", "hello")))
	eq(t, "/fr/foo/hello", m(u.RoutePath("posts", KV{"locale", "fr"}, "hello")))
	eq(t, "/en/bar", m(u.RoutePath("opt")))
	eq(t, "/en/bar/x", m(u.RoutePath("opt", "x")))

	// Binding-field defaults use the "name:field" key.
	g.Defaults(map[string]string{"post:slug": "default-slug"})
	eq(t, "/en/foo/default-slug", m(u.RoutePath("posts")))

	// Request defaults override generator defaults for this request only.
	u.Defaults(map[string]string{"locale": "nl"})
	u.Defaults(map[string]string{"x": "y"})
	eq(t, "/nl/bar", m(u.RoutePath("opt")))
	eq(t, "/en/bar", m(g.For(ctxFor(t, "GET", "/")).RoutePath("opt")))
	if got := g.DefaultValues(); got["locale"] != "en" || len(got) != 2 {
		t.Fatalf("defaults = %v", got)
	}

	// For(nil).Defaults sets generator defaults.
	g.For(nil).Defaults(map[string]string{"locale": "es"})
	eq(t, "/es/bar", m(g.For(nil).RoutePath("opt")))
	if NewURLGenerator(nil).DefaultValues() == nil {
		t.Fatal("DefaultValues must not return nil")
	}
}

func TestURLCurrentFullPrevious(t *testing.T) {
	g := NewURLGenerator(nil)
	c := ctxFor(t, "GET", "http://www.foo.com/bar/baz?x=1")
	u := g.For(c)
	eq(t, "http://www.foo.com/bar/baz", u.Current())
	eq(t, "http://www.foo.com/bar/baz?x=1", u.Full())

	eq(t, "http://www.foo.com", u.Previous())
	eq(t, "http://www.foo.com/fallback", u.Previous("fallback"))
	eq(t, "/", u.PreviousPath())

	c.R.Header.Set("Referer", "http://www.foo.com/previous?q=1")
	eq(t, "http://www.foo.com/previous?q=1", u.Previous())
	eq(t, "/previous", u.PreviousPath())

	c.R.Header.Del("Referer")
	s := newFakeSession()
	httpKit.SetSession(c, s)
	s.SetPreviousURL("http://www.foo.com/from-session/")
	eq(t, "http://www.foo.com/from-session/", u.Previous())
	eq(t, "/from-session", u.PreviousPath())

	n := g.For(nil)
	eq(t, "http://localhost", n.Current())
	eq(t, "http://localhost", n.Full())
	eq(t, "http://localhost", n.Previous())
}

func TestIsValidURL(t *testing.T) {
	for _, s := range []string{"http://a.b", "https://a.b/c", "//cdn", "#x", "mailto:x", "tel:1", "sms:1", "ftp://host/x"} {
		if !IsValidURL(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []string{"foo/bar", "/foo", "", "foo:bar"} {
		if IsValidURL(s) {
			t.Errorf("%q should not be valid", s)
		}
	}
}

func signedSetup(t *testing.T, keys ...string) (*Router, *URLGenerator) {
	t.Helper()
	r := New()
	r.Get("foo", noop).As("foo")
	r.Get("foo/{id}", noop).As("foo.id")
	r.Get("bar/{signature}", noop).As("reserved")
	if len(keys) == 0 {
		keys = []string{"secret"}
	}
	return r, NewURLGenerator(r, WithKeys(keys...))
}

func TestSignedURL(t *testing.T) {
	_, g := signedSetup(t)
	u := g.For(ctxFor(t, "GET", "http://www.foo.com/"))
	signed := must(t)(u.SignedRoute("foo"))

	if g.VerifySignature(ctxFor(t, "GET", signed)) != nil {
		t.Fatalf("signature of %s should be valid", signed)
	}
	if g.VerifySignature(ctxFor(t, "GET", signed+"?tampered=true")) == nil {
		t.Fatal("tampered URL must be rejected")
	}
	tampered := ctxFor(t, "GET", signed+"&tampered=true")
	if g.VerifySignature(tampered) == nil {
		t.Fatal("tampered URL must be rejected")
	}
	if g.VerifySignature(tampered, Ignore("tampered")) != nil {
		t.Fatal("ignored parameter should be skipped")
	}
	if g.VerifySignature(tampered, IgnoreFunc(func(p string) bool { return p == "tampered" })) != nil {
		t.Fatal("ignored parameter (func) should be skipped")
	}
	if g.VerifySignature(ctxFor(t, "GET", "http://www.foo.com/foo")) == nil {
		t.Fatal("missing signature must be rejected")
	}
	if g.VerifySignature(ctxFor(t, "GET", "http://www.foo.com/foo?signature[]=x")) == nil {
		t.Fatal("array signature must be rejected")
	}

	withParams := must(t)(u.SignedRoute("foo.id", 5, KV{"b", "2"}, KV{"a", "1"}))
	eq(t, "http://www.foo.com/foo/5?a=1&b=2&signature=", withParams[:strings.Index(withParams, "signature=")+10])
	if g.VerifySignature(ctxFor(t, "GET", withParams)) != nil {
		t.Fatal("signed URL with parameters should be valid")
	}
}

func TestSignedRelativeURL(t *testing.T) {
	_, g := signedSetup(t)
	u := g.For(ctxFor(t, "GET", "http://www.foo.com/"))
	rel := must(t)(u.SignedRoutePath("foo"))
	if !strings.HasPrefix(rel, "/foo?signature=") {
		t.Fatalf("got %s", rel)
	}
	if g.VerifySignature(ctxFor(t, "GET", "http://other.host"+rel), Relative()) != nil {
		t.Fatal("relative signature should be valid on any host")
	}
	if g.VerifySignature(ctxFor(t, "GET", "http://other.host"+rel+"&tampered=true"), Relative()) == nil {
		t.Fatal("tampered relative URL must be rejected")
	}
}

func TestTemporarySignedURL(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	chrono.SetDefault(t, chrono.NewFake(now))
	_, g := signedSetup(t)
	u := g.For(ctxFor(t, "GET", "http://www.foo.com/"))

	signed := must(t)(u.TemporarySignedRoute("foo", now.Add(time.Minute)))
	if !strings.Contains(signed, "expires=1700000060") {
		t.Fatalf("got %s", signed)
	}
	if g.VerifySignature(ctxFor(t, "GET", signed)) != nil {
		t.Fatal("unexpired signature should be valid")
	}
	expired := must(t)(u.TemporarySignedRoute("foo", now.Add(-time.Second)))
	ec := ctxFor(t, "GET", expired)
	if !g.correctSignature(ec, true, nil) || g.signatureNotExpired(ec) || g.VerifySignature(ec) == nil {
		t.Fatal("expired signature must be correct but expired")
	}
	rel := must(t)(u.TemporarySignedRoutePath("foo", now.Add(time.Hour)))
	if g.VerifySignature(ctxFor(t, "GET", rel), Relative()) != nil {
		t.Fatal("relative temporary signature should be valid")
	}
	ttl := must(t)(u.TemporarySignedRouteFor("foo", 2*time.Minute))
	if !strings.Contains(ttl, "expires=1700000120") {
		t.Fatalf("got %s", ttl)
	}

	if g.signatureNotExpired(ctxFor(t, "GET", "/foo?expires[]=1")) {
		t.Fatal("array expires must be rejected")
	}
	if g.signatureNotExpired(ctxFor(t, "GET", "/foo?expires=abc")) {
		t.Fatal("non-numeric expires must be rejected")
	}
	if !g.signatureNotExpired(ctxFor(t, "GET", "/foo?expires=")) {
		t.Fatal("empty expires does not expire")
	}
}

func TestSignedURLReservedParameters(t *testing.T) {
	_, g := signedSetup(t)
	u := g.For(nil)
	if _, err := u.SignedRoute("foo", KV{"signature", "x"}); err == nil || !strings.Contains(err.Error(), `"Signature" is a reserved parameter`) {
		t.Fatalf("got %v", err)
	}
	if _, err := u.SignedRoute("foo", KV{"expires", 1}); err == nil || !strings.Contains(err.Error(), `"Expires" is a reserved parameter`) {
		t.Fatalf("got %v", err)
	}
	if _, err := u.SignedRoute("missing"); err == nil {
		t.Fatal("want route not found")
	}
	if _, err := u.SignedRoute("foo.id"); err == nil {
		t.Fatal("want missing parameter error")
	}
	if _, err := NewURLGenerator(New()).For(nil).SignedRoute("foo"); err == nil {
		t.Fatal("want no-key error")
	}
	if _, err := NewURLGenerator(nil, WithKeys("k")).For(nil).SignedRoute("foo"); err == nil {
		t.Fatal("want route not found without router")
	}
}

func TestSignedURLKeyRotation(t *testing.T) {
	_, g := signedSetup(t, "first-secret")
	first := ctxFor(t, "GET", must(t)(g.For(nil).SignedRoute("foo")))
	if g.VerifySignature(first) != nil {
		t.Fatal("first should be valid")
	}
	g2 := g.With(WithKeys("second-secret"))
	if g2.VerifySignature(first) == nil {
		t.Fatal("other key must reject")
	}
	second := ctxFor(t, "GET", must(t)(g2.For(nil).SignedRoute("foo")))
	if g2.VerifySignature(second) != nil || g.VerifySignature(second) == nil {
		t.Fatal("second key mismatch")
	}
	g3 := g.With(WithKeyResolver(func() []string { return []string{"first-secret", "second-secret"} }))
	if g3.VerifySignature(first) != nil || g3.VerifySignature(second) != nil {
		t.Fatal("previous keys must be accepted")
	}
}

func TestRouterURLGenerator(t *testing.T) {
	r := New()
	r.Get("posts/{post}", func(c *http.Ctx) error {
		s, err := URLFor(c).RoutePath("posts.show", "9")
		if err != nil {
			return err
		}
		_, err = c.W.WriteString(s)
		return err
	}).As("posts.show")
	g := r.URL()
	if r.URL() != g {
		t.Fatal("URL must return the same generator")
	}
	if w := serve(t, r, "GET", "/posts/1"); w.Body.String() != "/posts/9" {
		t.Fatalf("body = %q", w.Body.String())
	}
	custom := NewURLGenerator(r, WithRootURL("https://x.test"))
	r.SetURLGenerator(custom)
	if r.URL() != custom {
		t.Fatal("SetURLGenerator not applied")
	}
	eq(t, "http://www.foo.com/a", URLFor(ctxFor(t, "GET", "http://www.foo.com/")).To("a"))

	// Compiled routes use the cached parameter list.
	mustCompile(t, r)
	eq(t, "https://x.test/posts/3", must(t)(custom.For(nil).Route("posts.show", 3)))
	rt, _ := r.ByName("posts.show")
	eq(t, "/posts/4", must(t)(custom.For(nil).ToRoute(rt, false, 4)))
}

func TestParamString(t *testing.T) {
	for want, v := range map[string]any{
		"a": "a", "k": routeModel{key: "k"}, "1": true, "0": false, "": nil,
		"7": int64(7), "8": uint64(8), "1.5": 1.5, "2s": 2 * time.Second,
	} {
		if got := paramString(v); got != want {
			t.Errorf("paramString(%v) = %q, want %q", v, got, want)
		}
	}
	if stripRoot("//cdn.x/a") != "/a" || stripRoot("http://x?q") != "?q" {
		t.Fatal("stripRoot")
	}
	if eachBrace("a{b", func(string) string { return "" }) != "a{b" {
		t.Fatal("unterminated brace")
	}
}

func BenchmarkURLRoute(b *testing.B) {
	r := New()
	r.Get("/users/{user}/posts/{post}", noop).As("posts.show")
	if err := r.Compile(); err != nil {
		b.Fatal(err)
	}
	u := NewURLGenerator(r, WithRootURL("https://example.com")).For(nil)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := u.Route("posts.show", 42, 7); err != nil {
			b.Fatal(err)
		}
	}
}
