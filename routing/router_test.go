package routing

import (
	"errors"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func text(s string) http.Handler {
	return func(c *http.Ctx) error {
		_, err := c.W.WriteString(s)
		return err
	}
}

// echoParams writes the matched parameters as "k=v;k=v".
func echoParams(c *http.Ctx) error {
	var parts []string
	for _, p := range c.Params() {
		parts = append(parts, p.Key+"="+p.Value)
	}
	_, err := c.W.WriteString(strings.Join(parts, ";"))
	return err
}

func serve(t testing.TB, r *Router, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func mustCompile(t testing.TB, r *Router) {
	t.Helper()
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
}

func TestBasicDispatching(t *testing.T) {
	// Source: RoutingRouteTest::testBasicDispatchingOfRoutes
	tests := []struct {
		name     string
		register func(r *Router)
		method   string
		target   string
		want     string
		status   int
	}{
		{"static", func(r *Router) { r.Get("foo/bar", text("hello")) }, "GET", "/foo/bar", "hello", 200},
		{"get and post", func(r *Router) {
			r.Get("foo/bar", text("hello"))
			r.Post("foo/bar", text("post hello"))
		}, "POST", "/foo/bar", "post hello", 200},
		{"param", func(r *Router) { r.Get("foo/{bar}", echoParams) }, "GET", "/foo/taylor", "bar=taylor", 200},
		{"optional absent", func(r *Router) { r.Get("foo/{bar}/{baz?}", echoParams) }, "GET", "/foo/taylor", "bar=taylor", 200},
		{"optional present", func(r *Router) { r.Get("foo/{bar}/{baz?}", echoParams) }, "GET", "/foo/taylor/25", "bar=taylor;baz=25", 200},
		{"optionals after static", func(r *Router) { r.Get("foo/{name}/boom/{age?}/{location?}", echoParams) },
			"GET", "/foo/taylor/boom/30", "name=taylor;age=30", 200},
		{"leading param with optional", func(r *Router) { r.Get("{bar}/{baz?}", echoParams) }, "GET", "/taylor", "bar=taylor", 200},
		{"only optional, root", func(r *Router) { r.Get("{baz?}", echoParams) }, "GET", "/", "", 200},
		{"only optional, value", func(r *Router) { r.Get("{baz?}", echoParams) }, "GET", "/30", "baz=30", 200},
		{"two optionals, none", func(r *Router) { r.Get("{foo?}/{baz?}", echoParams) }, "GET", "/", "", 200},
		{"two optionals, one", func(r *Router) { r.Get("{foo?}/{baz?}", echoParams) }, "GET", "/fred", "foo=fred", 200},
		{"two optionals, both", func(r *Router) { r.Get("{foo?}/{baz?}", echoParams) }, "GET", "/fred/30", "foo=fred;baz=30", 200},
		{"decoded once", func(r *Router) { r.Get("foo/{file}", echoParams) }, "GET", "/foo/oxygen%2520", "file=oxygen%20", 200},
		{"patch", func(r *Router) { r.Patch("foo/bar", text("bar")) }, "PATCH", "/foo/bar", "bar", 200},
		{"later registration wins", func(r *Router) {
			r.Get("foo/bar", text("first"))
			r.Get("foo/bar", text("second"))
		}, "GET", "/foo/bar", "second", 200},
		{"unicode path", func(r *Router) { r.Get("foo/bar/åαф", text("hello")) }, "GET", "/foo/bar/%C3%A5%CE%B1%D1%84", "hello", 200},
		{"trailing slash", func(r *Router) { r.Get("foo/bar", text("hello")) }, "GET", "/foo/bar/", "hello", 200},
		{"leading slash in definition", func(r *Router) { r.Get("/foo", text("hello")) }, "GET", "/foo", "hello", 200},
		{"root", func(r *Router) { r.Get("/", text("home")) }, "GET", "/", "home", 200},
		// Source: RoutingRouteTest::testRoutesDontMatchNonMatchingPathsWithLeadingOptionals
		{"no match beyond optional", func(r *Router) { r.Get("{baz?}", echoParams) }, "GET", "/foo/bar", "Not Found", 404},
		{"static beats param", func(r *Router) {
			r.Get("posts/{post}", text("show"))
			r.Get("posts/create", text("create"))
		}, "GET", "/posts/create", "create", 200},
		{"backtracks from static", func(r *Router) {
			r.Get("a/b/c", text("static"))
			r.Get("a/{x}/d", echoParams)
		}, "GET", "/a/b/d", "x=b", 200},
		{"case sensitive", func(r *Router) { r.Get("Foo", text("x")) }, "GET", "/foo", "Not Found", 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New()
			tt.register(r)
			w := serve(t, r, tt.method, tt.target)
			if w.Code != tt.status || w.Body.String() != tt.want {
				t.Errorf("got %d %q, want %d %q", w.Code, w.Body.String(), tt.status, tt.want)
			}
		})
	}
}

func TestHeadAndAny(t *testing.T) {
	// Source: RoutingRouteTest::testBasicDispatchingOfRoutes (HEAD cases)
	r := New()
	r.Get("foo/bar", text("hello"))
	r.Any("any", text("hello"))
	for _, target := range []string{"/foo/bar", "/any"} {
		if w := serve(t, r, "HEAD", target); w.Code != 200 {
			t.Errorf("HEAD %s = %d", target, w.Code)
		}
	}
	for _, m := range verbs {
		if w := serve(t, r, m, "/any"); w.Code != 200 {
			t.Errorf("%s /any = %d", m, w.Code)
		}
	}
	// Source: RoutingRouteTest::testAnyRoutesRespondToQueryRequests, testQueryRoutesAreDispatched
	r2 := New()
	r2.Query("search", text("q"))
	if w := serve(t, r2, "QUERY", "/search"); w.Body.String() != "q" {
		t.Errorf("QUERY = %d %q", w.Code, w.Body.String())
	}
}

func TestOptionsAndMethodNotAllowed(t *testing.T) {
	// Source: RoutingRouteTest::testOptionsResponsesAreGeneratedByDefault, testHeadDispatcher
	tests := []struct {
		name     string
		register func(r *Router)
		allow    string
	}{
		{"get and post", func(r *Router) {
			r.Get("foo/bar", text("hello"))
			r.Post("foo/bar", text("hello"))
		}, "GET,HEAD,POST"},
		{"match get post", func(r *Router) { r.Match([]string{"GET", "POST"}, "foo/bar", text("bar")) }, "GET,HEAD,POST"},
		{"match get", func(r *Router) { r.Match([]string{"get"}, "foo/bar", text("bar")) }, "GET,HEAD"},
		{"match post", func(r *Router) { r.Match([]string{"POST"}, "foo/bar", text("bar")) }, "POST"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New()
			tt.register(r)
			w := serve(t, r, "OPTIONS", "/foo/bar")
			if w.Code != 200 || w.Header().Get("Allow") != tt.allow || w.Body.Len() != 0 {
				t.Errorf("OPTIONS = %d allow=%q body=%q", w.Code, w.Header().Get("Allow"), w.Body.String())
			}
		})
	}

	r := New()
	r.Post("foo", text("x"))
	r.Match([]string{"CUSTOM"}, "foo", text("x"))
	w := serve(t, r, "GET", "/foo")
	if w.Code != 405 || w.Header().Get("Allow") != "POST,CUSTOM" {
		t.Errorf("405 = %d allow=%q", w.Code, w.Header().Get("Allow"))
	}
	if w := serve(t, r, "CUSTOM", "/foo"); w.Code != 200 {
		t.Errorf("custom method = %d", w.Code)
	}
}

func TestWhereConstraints(t *testing.T) {
	// Source: RoutingRouteTest::testWherePatternsProperlyFilter
	tests := []struct {
		name   string
		route  func(r *Router) *Route
		target string
		match  bool
	}{
		{"number ok", func(r *Router) *Route { return r.Get("foo/{bar}", echoParams).Where("bar", "[0-9]+") }, "/foo/123", true},
		{"number bad", func(r *Router) *Route { return r.Get("foo/{bar}", echoParams).Where("bar", "[0-9]+") }, "/foo/123abc", false},
		{"alternation ok", func(r *Router) *Route { return r.Get("foo/{bar}", echoParams).Where("bar", "123|456") }, "/foo/123", true},
		{"alternation anchored", func(r *Router) *Route { return r.Get("foo/{bar}", echoParams).Where("bar", "123|456") }, "/foo/123abc", false},
		{"optional ok", func(r *Router) *Route { return r.Get("foo/{bar?}", echoParams).Where("bar", "[0-9]+") }, "/foo/123", true},
		{"two optionals", func(r *Router) *Route { return r.Get("foo/{bar?}/{baz?}", echoParams).Where("bar", "[0-9]+") }, "/foo/123", true},
		{"two optionals both", func(r *Router) *Route { return r.Get("foo/{bar?}/{baz?}", echoParams).Where("bar", "[0-9]+") }, "/foo/123/foo", true},
		{"optional bad", func(r *Router) *Route { return r.Get("foo/{bar?}", echoParams).Where("bar", "[0-9]+") }, "/foo/123abc", false},
		{"whereIn in mixed segment ok", func(r *Router) *Route {
			return r.Get("{subdomain}.awesome.test", echoParams).WhereIn("subdomain", "one", "two")
		}, "/one.awesome.test", true},
		{"whereIn in mixed segment bad", func(r *Router) *Route {
			return r.Get("{subdomain}.awesome.test", echoParams).WhereIn("subdomain", "one", "two")
		}, "/test.awesome.test", false},
		{"whereNumber", func(r *Router) *Route { return r.Get("u/{id}", echoParams).WhereNumber("id") }, "/u/x", false},
		{"whereAlpha", func(r *Router) *Route { return r.Get("u/{id}", echoParams).WhereAlpha("id") }, "/u/abc", true},
		{"whereAlphaNumeric", func(r *Router) *Route { return r.Get("u/{id}", echoParams).WhereAlphaNumeric("id") }, "/u/a-1", false},
		{"whereUuid", func(r *Router) *Route { return r.Get("u/{id}", echoParams).WhereUUID("id") }, "/u/123e4567-e89b-12d3-a456-426614174000", true},
		{"whereUlid", func(r *Router) *Route { return r.Get("u/{id}", echoParams).WhereULID("id") }, "/u/01ARZ3NDEKTSV4RRFFQ69G5FAV", true},
		{"whereIn quoted", func(r *Router) *Route { return r.Get("u/{id}", echoParams).WhereIn("id", "a.b") }, "/u/axb", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New()
			tt.route(r)
			w := serve(t, r, "GET", tt.target)
			if (w.Code == 200) != tt.match {
				t.Errorf("%s: status %d, want match=%v", tt.target, w.Code, tt.match)
			}
		})
	}
}

func TestConstrainedBeforeUnconstrained(t *testing.T) {
	r := New()
	r.Get("posts/{slug}", text("slug"))
	r.Get("posts/{id}", text("id")).WhereNumber("id")
	if w := serve(t, r, "GET", "/posts/12"); w.Body.String() != "id" {
		t.Errorf("numeric = %q", w.Body.String())
	}
	if w := serve(t, r, "GET", "/posts/hello"); w.Body.String() != "slug" {
		t.Errorf("slug = %q", w.Body.String())
	}
}

func TestMixedSegments(t *testing.T) {
	// Source: RoutingRouteTest::testNonGreedyMatches, testDotDoesNotMatchEverything
	r := New()
	r.Get("images/{id}.{ext}", echoParams)
	for target, want := range map[string]string{
		"/images/1.png":  "id=1;ext=png",
		"/images/12.png": "id=12;ext=png",
	} {
		if w := serve(t, r, "GET", target); w.Body.String() != want {
			t.Errorf("%s = %q, want %q", target, w.Body.String(), want)
		}
	}
	if w := serve(t, r, "GET", "/images/12"); w.Code != 404 {
		t.Errorf("no extension should not match, got %d", w.Code)
	}
}

func TestCatchAll(t *testing.T) {
	// Source: RoutingRouteTest::testLeadingParamDoesntReceiveForwardSlashOnEmptyPath
	r := New()
	r.Get("{one?}", echoParams).Where("one", "(.+)")
	for target, want := range map[string]string{
		"/":            "",
		"/foo":         "one=foo",
		"/foo/bar/baz": "one=foo/bar/baz",
	} {
		if w := serve(t, r, "GET", target); w.Code != 200 || w.Body.String() != want {
			t.Errorf("%s = %d %q, want %q", target, w.Code, w.Body.String(), want)
		}
	}

	r2 := New()
	r2.Get("docs/{path}", echoParams).Where("path", ".*")
	r2.Get("docs/intro", text("intro"))
	if w := serve(t, r2, "GET", "/docs/intro"); w.Body.String() != "intro" {
		t.Errorf("static should beat catch-all, got %q", w.Body.String())
	}
	if w := serve(t, r2, "GET", "/docs/a/b/c"); w.Body.String() != "path=a/b/c" {
		t.Errorf("catch-all = %q", w.Body.String())
	}
}

func TestDefaults(t *testing.T) {
	// Source: RoutingRouteTest::testRouteParametersDefaultValue
	r := New()
	r.Get("foo/{bar?}", echoParams).Defaults("bar", "foo")
	if w := serve(t, r, "GET", "/foo"); w.Body.String() != "bar=foo" {
		t.Errorf("default = %q", w.Body.String())
	}
	if w := serve(t, r, "GET", "/foo/bar"); w.Body.String() != "bar=bar" {
		t.Errorf("given = %q", w.Body.String())
	}
}

func TestDomains(t *testing.T) {
	// Source: RoutingRouteTest::testBasicDispatchingOfRoutes (domains),
	// testRouteDomainRegistration, testRoutesDontMatchNonMatchingDomain
	r := New()
	r.Get("foo/bar", echoParams).Domain("api.{name}.bar")
	r.Get("foo/bar", echoParams).Domain("api.{name}.baz")
	r.Get("foo/{age}", echoParams).Domain("api.{name}.bar")
	r.Get("static", text("static")).Domain("api.foo.bar")
	r.Get("foo/bar", text("any host"))

	tests := []struct{ target, want string }{
		{"http://api.taylor.bar/foo/bar", "name=taylor"},
		{"http://api.dayle.baz/foo/bar", "name=dayle"},
		{"http://api.taylor.bar/foo/25", "name=taylor;age=25"},
		{"http://API.FOO.BAR:8080/static", "static"},
		{"http://other.host/foo/bar", "any host"},
	}
	for _, tt := range tests {
		if w := serve(t, r, "GET", tt.target); w.Body.String() != tt.want {
			t.Errorf("%s = %d %q, want %q", tt.target, w.Code, w.Body.String(), tt.want)
		}
	}
	if w := serve(t, r, "GET", "http://api.baz.boom/static"); w.Code != 404 {
		t.Errorf("non-matching domain = %d", w.Code)
	}

	g := New()
	g.Group(func(r *Router) { r.Get("x", echoParams) }, Domain("{account}.example.com"), Where("account", "[a-z]+"))
	if w := serve(t, g, "GET", "http://acme.example.com/x"); w.Body.String() != "account=acme" {
		t.Errorf("group domain = %q", w.Body.String())
	}
	if w := serve(t, g, "GET", "http://acme1.example.com/x"); w.Code != 404 {
		t.Errorf("constrained domain = %d", w.Code)
	}
	if w := serve(t, g, "GET", "http://[::1]:80/x"); w.Code != 404 {
		t.Errorf("ipv6 host = %d", w.Code)
	}
}

func TestFallback(t *testing.T) {
	r := New()
	r.Get("known", text("known"))
	r.Fallback(text("fallback"))
	tests := []struct {
		method, target string
		status         int
		body           string
	}{
		{"GET", "/known", 200, "known"},
		{"GET", "/unknown/deep", 200, "fallback"},
		{"GET", "/", 200, "fallback"},
		// As in the source, the GET fallback makes other methods 405.
		{"POST", "/unknown", 405, "Method Not Allowed"},
	}
	for _, tt := range tests {
		w := serve(t, r, tt.method, tt.target)
		if w.Code != tt.status || w.Body.String() != tt.body {
			t.Errorf("%s %s = %d %q", tt.method, tt.target, w.Code, w.Body.String())
		}
	}
	routes := r.Routes()
	if !routes[1].IsFallback() || routes[1].URI() != "/{fallbackPlaceholder}" {
		t.Errorf("fallback route = %+v", routes[1].URI())
	}
}

func TestRedirectRoutes(t *testing.T) {
	// Source: RoutingRouteTest::testRouteRedirect, testRouteRedirectRetainsExistingStartingForwardSlash,
	// testRouteRedirectStripsMissingStartingForwardSlash, testRouteRedirectWithCustomStatus,
	// testRoutePermanentRedirect, testRouteRedirectExceptionWhenMissingExpectedParameters
	tests := []struct {
		name     string
		register func(r *Router)
		target   string
		status   int
		location string
	}{
		{"relative", func(r *Router) { r.RedirectRoute("contact_us", "contact") }, "/contact_us", 302, "contact"},
		{"absolute path", func(r *Router) { r.RedirectRoute("contact_us", "/contact") }, "/contact_us", 302, "/contact"},
		{"custom status", func(r *Router) { r.RedirectRoute("contact_us", "contact", 301) }, "/contact_us", 301, "contact"},
		{"permanent", func(r *Router) { r.PermanentRedirectRoute("contact_us", "contact") }, "/contact_us", 301, "contact"},
		{"with params", func(r *Router) { r.RedirectRoute("u/{user}", "/users/{user}") }, "/u/7", 302, "/users/7"},
		{"optional missing", func(r *Router) { r.RedirectRoute("u/{user?}", "/users/{user?}") }, "/u", 302, "/users"},
		{"redirect beats get", func(r *Router) {
			r.Get("contact_us", func(*http.Ctx) error { return errors.New("not reachable") })
			r.RedirectRoute("contact_us", "contact")
		}, "/contact_us", 302, "contact"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New()
			tt.register(r)
			w := serve(t, r, "GET", tt.target)
			if w.Code != tt.status || w.Header().Get("Location") != tt.location {
				t.Errorf("got %d %q", w.Code, w.Header().Get("Location"))
			}
		})
	}

	r := New()
	r.RedirectRoute("users", "users/{user}")
	if w := serve(t, r, "GET", "/users"); w.Code != 500 {
		t.Errorf("missing parameter = %d", w.Code)
	}
}

func TestHealth(t *testing.T) {
	r := New()
	r.Health("/up")
	if w := serve(t, r, "GET", "/up"); w.Code != 200 || w.Body.String() != "OK" {
		t.Errorf("health = %d %q", w.Code, w.Body.String())
	}
}

func TestErrorHandling(t *testing.T) {
	boom := errors.New("boom")
	var got error
	r := New(WithErrorHandler(func(c *http.Ctx, err error) {
		got = err
		c.W.WriteHeader(599)
	}))
	r.Get("fail", func(*http.Ctx) error { return boom })
	w := serve(t, r, "GET", "/fail")
	if !errors.Is(got, boom) || w.Code != 599 {
		t.Errorf("custom handler: got %v %d", got, w.Code)
	}

	d := New()
	d.Get("fail", func(*http.Ctx) error { return boom })
	d.Get("written", func(c *http.Ctx) error {
		c.W.WriteHeader(201)
		return boom
	})
	if w := serve(t, d, "GET", "/fail"); w.Code != 500 || w.Body.String() != "Internal Server Error" {
		t.Errorf("default handler = %d %q", w.Code, w.Body.String())
	}
	if w := serve(t, d, "GET", "/written"); w.Code != 201 {
		t.Errorf("already written = %d", w.Code)
	}
	d2 := New()
	d2.SetErrorHandler(func(c *http.Ctx, err error) { c.W.WriteHeader(418) })
	if w := serve(t, d2, "GET", "/missing"); w.Code != 418 {
		t.Errorf("SetErrorHandler = %d", w.Code)
	}
}

func TestCompileErrors(t *testing.T) {
	tests := []struct {
		name     string
		register func(r *Router)
		want     string
	}{
		{"bad constraint", func(r *Router) { r.Get("x/{id}", text("")).Where("id", "(") }, "invalid constraint"},
		{"bad param name", func(r *Router) { r.Get("x/{1d}", text("")) }, "invalid parameter name"},
		{"unbalanced", func(r *Router) { r.Get("x/{a}b}", text("")) }, "unbalanced"},
		{"unbalanced open", func(r *Router) { r.Get("x/a{b", text("")) }, "unbalanced"},
		{"repeated param", func(r *Router) { r.Get("{a}/{a}", text("")) }, "more than once"},
		{"unknown middleware", func(r *Router) { r.Get("x", text("")).Middleware("nope") }, "middleware [nope] is not defined"},
		{"duplicate name", func(r *Router) {
			r.Get("a", text("")).As("same")
			r.Get("b", text("")).As("same")
		}, "route name \"same\""},
		{"bad domain", func(r *Router) { r.Get("x", text("")).Domain("{a.b") }, "invalid domain"},
		{"bad global", func(r *Router) { r.Use("missing") }, "middleware [missing]"},
		{"nil factory", func(r *Router) {
			r.AliasMiddleware("nil", func([]string) http.Middleware { return nil })
			r.Get("x", text("")).Middleware("nil")
		}, "returned nil"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New()
			tt.register(r)
			err := r.Compile()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			// ServeHTTP reports the compile error through the error handler.
			if w := serve(t, r, "GET", "/x"); w.Code != 500 {
				t.Errorf("serve after failed compile = %d", w.Code)
			}
		})
	}
}

func TestRegistrationAfterCompilePanics(t *testing.T) {
	r := New()
	rt := r.Get("x", text(""))
	mustCompile(t, r)
	if err := r.Compile(); err != nil {
		t.Errorf("second Compile = %v", err)
	}
	for name, fn := range map[string]func(){
		"route":    func() { r.Get("y", text("")) },
		"mutate":   func() { rt.As("late") },
		"alias":    func() { r.AliasMiddleware("a", nil) },
		"group":    func() { r.Group(func(*Router) {}) },
		"resource": func() { r.Resource("photos", nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s after Compile did not panic", name)
				}
			}()
			fn()
		}()
	}
}

func TestNilHandlerAndBadEntryPanic(t *testing.T) {
	for name, fn := range map[string]func(){
		"nil handler": func() { New().Get("x", nil) },
		"bad entry":   func() { New().Get("x", text("")).Middleware(42) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", name)
				}
			}()
			fn()
		}()
	}
}

func TestRouteInfoAndHelpers(t *testing.T) {
	// Source: RoutingRouteTest::testBasicDispatchingOfRoutes (currentRouteNamed, is),
	// testFluentRouteNamingWithinAGroup
	r := New()
	var name string
	var is, isNot bool
	var current *Route
	r.Group(func(r *Router) {
		r.Get("bar", func(c *http.Ctx) error {
			name = c.Route().Name()
			is = c.RouteIs("foo.*", "x")
			isNot = c.RouteIs("baz")
			current = CurrentRoute(c)
			return nil
		}).As("bar")
	}, As("foo."))
	serve(t, r, "GET", "/bar")
	if name != "foo.bar" || !is || isNot || current == nil || !current.Named("fo*") || current.Named("x") {
		t.Errorf("name=%q is=%v isNot=%v", name, is, isNot)
	}
	rt, ok := r.ByName("foo.bar")
	if !ok || rt.URI() != "/bar" || strings.Join(rt.Methods(), ",") != "GET,HEAD" || rt.DomainPattern() != "" {
		t.Errorf("ByName = %+v %v", rt, ok)
	}
	if rt.Action() == "" || rt.Handler() == nil {
		t.Error("action/handler missing")
	}
	if !r.HasRoute("foo.bar") || r.HasRoute("foo.bar", "nope") || r.HasRoute() {
		t.Error("HasRoute")
	}

	// Outside a route, there is no current name.
	c := httpKit.Acquire(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	defer httpKit.Release(c)
	if c.Route() != nil || c.RouteIs("*") || CurrentRoute(c) != nil {
		t.Error("helpers without a route")
	}
	var unnamed Route
	if unnamed.Named("*") {
		t.Error("unnamed route matched a name pattern")
	}
}

func TestRouteAccessors(t *testing.T) {
	r := New()
	rt := r.Get("posts/{post:slug}/{page?}", echoParams).
		Defaults("page", "1").ScopeBindings().WithTrashed().Prefix("blog")
	mustCompile(t, r)
	if rt.URI() != "/blog/posts/{post}/{page?}" || rt.BindingField("post") != "slug" || rt.BindingFields()["post"] != "slug" {
		t.Errorf("uri=%s fields=%v", rt.URI(), rt.BindingFields())
	}
	if strings.Join(rt.ParameterNames(), ",") != "post,page" || rt.DefaultValues()["page"] != "1" {
		t.Errorf("params=%v defaults=%v", rt.ParameterNames(), rt.DefaultValues())
	}
	if !rt.EnforcesScopedBindings() || rt.PreventsScopedBindings() || !rt.AllowsTrashed() {
		t.Error("binding flags")
	}
	r2 := New()
	rt2 := r2.Get("x/{a}", text("")).Where("a", "[a-z]+").WithoutScopedBindings()
	if rt2.EnforcesScopedBindings() || !rt2.PreventsScopedBindings() || rt2.Wheres()["a"] != "[a-z]+" || rt2.IsFallback() {
		t.Error("flags on second route")
	}
	if (&Route{}).EnforcesScopedBindings() {
		t.Error("default should not enforce")
	}
}

func TestRoutePrefixing(t *testing.T) {
	// Source: RoutingRouteTest::testRoutePrefixing, testRoutePrefixParameterParsing
	tests := []struct{ uri, prefix, want string }{
		{"foo/bar", "prefix", "/prefix/foo/bar"},
		{"foo/bar", "/", "/foo/bar"},
		{"/", "prefix", "/prefix"},
		{"/", "/", "/"},
	}
	for _, tt := range tests {
		r := New()
		if got := r.Get(tt.uri, text("")).Prefix(tt.prefix).URI(); got != tt.want {
			t.Errorf("prefix(%q) on %q = %q, want %q", tt.prefix, tt.uri, got, tt.want)
		}
	}
	r := New()
	var rt *Route
	r.Group(func(r *Router) { rt = r.Get("/foo", text("")) }, Prefix("profiles/{user:username}/portfolios"))
	if rt.URI() != "/profiles/{user}/portfolios/foo" || rt.BindingField("user") != "username" {
		t.Errorf("uri=%s fields=%v", rt.URI(), rt.BindingFields())
	}
}

func TestGlobalPatterns(t *testing.T) {
	// Source: RoutingRouteTest::testRouterPatternSetting
	r := New()
	r.Pattern("test", "pattern")
	r.Patterns(map[string]string{"id": "[0-9]+"})
	if p := r.GlobalPatterns(); p["test"] != "pattern" || p["id"] != "[0-9]+" {
		t.Errorf("patterns = %v", p)
	}
	r.Get("u/{id}", echoParams)
	r.Get("v/{id}", echoParams).Where("id", "[a-z]+")
	if w := serve(t, r, "GET", "/u/abc"); w.Code != 404 {
		t.Errorf("global pattern ignored: %d", w.Code)
	}
	if w := serve(t, r, "GET", "/v/abc"); w.Code != 200 {
		t.Errorf("route where should override: %d", w.Code)
	}
}

func TestManyParamsSpill(t *testing.T) {
	var segs []string
	for i := range 20 {
		segs = append(segs, "{p"+string(rune('a'+i))+"}")
	}
	r := New()
	r.Get(strings.Join(segs, "/"), func(c *http.Ctx) error {
		_, err := c.W.WriteString(c.Param("pa") + c.Param("pt"))
		return err
	})
	var vals []string
	for i := range 20 {
		vals = append(vals, string(rune('A'+i)))
	}
	if w := serve(t, r, "GET", "/"+strings.Join(vals, "/")); w.Body.String() != "AT" {
		t.Errorf("got %q", w.Body.String())
	}
}

func TestManyStaticChildren(t *testing.T) {
	r := New()
	for i := range 20 {
		name := "s" + string(rune('a'+i))
		r.Get(name, text(name))
	}
	if w := serve(t, r, "GET", "/sq"); w.Body.String() != "sq" {
		t.Errorf("map lookup = %q", w.Body.String())
	}
}

func TestDefaultErrorHandlerHeadersAndUnknownStatus(t *testing.T) {
	r := New()
	r.Get("x", func(*http.Ctx) error {
		return &statusErr{}
	})
	if w := serve(t, r, "GET", "/x"); w.Code != 599 || w.Body.String() != "HTTP error 599" {
		t.Errorf("unknown status = %d %q", w.Code, w.Body.String())
	}
}

type statusErr struct{}

func (*statusErr) Error() string   { return "custom" }
func (*statusErr) StatusCode() int { return 599 }

func TestServeIsSafeConcurrently(t *testing.T) {
	r := New()
	r.Get("a/{b}", echoParams)
	done := make(chan bool)
	for range 8 {
		go func() {
			for range 50 {
				req := httptest.NewRequest("GET", "/a/x", nil)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				if w.Body.String() != "b=x" {
					t.Error("bad body", w.Body.String())
				}
			}
			done <- true
		}()
	}
	for range 8 {
		<-done
	}
}

var _ stdhttp.Handler = (*Router)(nil)
var _ http.RouteInfo = (*Route)(nil)

// An HTML form reaches PUT, PATCH and DELETE routes with a _method field
// or the X-HTTP-Method-Override header on a POST request.
func TestMethodSpoofing(t *testing.T) {
	r := New()
	seen := func(c *http.Ctx) error { return c.String(200, c.Method()+" "+c.InputString("name")) }
	r.Patch("/profile", seen)
	r.Delete("/profile", seen)
	r.Get("/profile", seen)

	post := func(body, contentType string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/profile", strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if len(header) > 0 {
			req.Header.Set("X-HTTP-Method-Override", header[0])
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	const form = "application/x-www-form-urlencoded"
	if w := post("_method=patch&name=Ann", form); w.Code != 200 || w.Body.String() != "PATCH Ann" {
		t.Errorf("form _method: %d %q", w.Code, w.Body.String())
	}
	if w := post("", "", "DELETE"); w.Code != 200 || w.Body.String() != "DELETE " {
		t.Errorf("header override: %d %q", w.Code, w.Body.String())
	}
	// Only PUT, PATCH and DELETE: a POST cannot become a GET.
	if w := post("_method=GET", form); w.Code != 405 {
		t.Errorf("_method=GET: status %d, want 405", w.Code)
	}
	// A JSON body is not a form.
	if w := post(`{"_method":"DELETE"}`, "application/json"); w.Code != 405 {
		t.Errorf("JSON _method: status %d, want 405", w.Code)
	}
}
