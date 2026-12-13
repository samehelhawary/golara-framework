package routing

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func TestSortedMiddleware(t *testing.T) {
	// Source: RoutingSortedMiddlewareTest::testMiddlewareCanBeSortedByPriority
	priority := map[string]int{"First": 0, "Second": 1, "Third": 2}
	in := []any{"Something", "Something", "Something", "Something", "Second", "Otherthing", "First:api", "Third:foo", "First:foo,bar", "Third", "Second"}
	want := []any{"Something", "First:api", "First:foo,bar", "Second", "Otherthing", "Third:foo", "Third"}
	if got := sortMiddleware(priority, in); !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}

	if got := sortMiddleware(nil, []any{}); len(got) != 0 {
		t.Errorf("empty = %v", got)
	}
	in = []any{"First", "Second", "Third"}
	if got := sortMiddleware(priority, slices.Clone(in)); !slices.Equal(got, in) {
		t.Errorf("sorted = %v", got)
	}
}

func TestSortedMiddlewareKeepsUnnamed(t *testing.T) {
	// Source: RoutingSortedMiddlewareTest::testItDoesNotMoveNonStringValues
	mw := http.Middleware(func(next http.Handler) http.Handler { return next })
	priority := map[string]int{"First": 0, "Second": 1}
	got := sortMiddleware(priority, []any{"Second", mw, "First", mw})
	// First moves to Second's index; the values stay after them.
	if len(got) != 4 || got[0] != "First" || got[1] != "Second" {
		t.Errorf("got %v", got)
	}
}

// recorder returns a factory whose middleware appends its name and params.
func recorder(log *[]string, name string) MiddlewareFactory {
	return func(params []string) http.Middleware {
		label := name
		if len(params) > 0 {
			label += ":" + strings.Join(params, ",")
		}
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				*log = append(*log, label)
				return next(c)
			}
		}
	}
}

func TestMiddlewareRegistry(t *testing.T) {
	// Source: RoutingRouteTest::testMiddlewareGroupsCanBeDefined...,
	// testMiddlewareCanBeAssignedWithParameters, testRouteMiddlewareMergeWithMiddlewareAttributesAsStrings
	var log []string
	r := New()
	r.SetPriority([]string{"session", "auth"})
	for _, n := range []string{"session", "auth", "throttle", "log", "csrf", "global"} {
		r.AliasMiddleware(n, recorder(&log, n))
	}
	r.MiddlewareGroup("web", "session", "csrf")
	r.MiddlewareGroup("nested", "web", "log")
	r.PrependToGroup("web", "log")
	r.AppendToGroup("web", "log") // already present: ignored
	r.AppendToGroup("api", "throttle:60,1")
	r.PrependToGroup("api", "throttle:60,1")
	r.Use("global")
	inline := http.Middleware(func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			log = append(log, "inline")
			return next(c)
		}
	})

	r.Get("a", text("a")).Middleware("auth", "nested", inline)
	r.Get("b", text("b")).Middleware("api", "web").WithoutMiddleware("csrf", "throttle")
	r.Get("c", text("c")).Middleware(func(next http.Handler) http.Handler { return next })

	if !r.HasMiddlewareGroup("web") || r.HasMiddlewareGroup("nope") {
		t.Error("HasMiddlewareGroup")
	}
	if g := r.MiddlewareGroups()["web"]; fmt.Sprint(g) != "[log session csrf]" {
		t.Errorf("web group = %v", g)
	}
	if fmt.Sprint(r.Priority()) != "[session auth]" {
		t.Errorf("priority = %v", r.Priority())
	}

	serve(t, r, "GET", "/a")
	if got := strings.Join(log, " "); got != "global session auth log csrf inline" {
		t.Errorf("a = %q", got)
	}
	log = nil
	serve(t, r, "GET", "/b")
	if got := strings.Join(log, " "); got != "global log session" {
		t.Errorf("b = %q", got)
	}
	log = nil
	serve(t, r, "GET", "/missing")
	if got := strings.Join(log, " "); got != "global" {
		t.Errorf("global on 404 = %q", got)
	}

	a := r.Routes()[0]
	if fmt.Sprint(a.GatheredMiddleware()[:4]) != "[session auth log csrf]" {
		t.Errorf("gathered = %v", a.GatheredMiddleware())
	}
}

func TestMiddlewareGroupSelfReference(t *testing.T) {
	// Source: RoutingRouteTest::testMiddlewareGroupsCannotReferenceThemselves (exception message)
	r := New()
	r.MiddlewareGroup("a", "b")
	r.MiddlewareGroup("b", "a")
	r.Get("x", text("")).Middleware("a")
	err := r.Compile()
	if err == nil || !strings.Contains(err.Error(), "middleware group is referencing itself") {
		t.Fatalf("err = %v", err)
	}

	r2 := New()
	r2.MiddlewareGroup("a", "a")
	r2.Get("x", text("")).Middleware("ok").WithoutMiddleware("a")
	r2.AliasMiddleware("ok", Simple(func(n http.Handler) http.Handler { return n }))
	if err := r2.Compile(); err == nil {
		t.Fatal("excluded self-referencing group should fail")
	}
}

func TestMiddlewareParamsAndPriorityLevels(t *testing.T) {
	var log []string
	r := New()
	for _, n := range []string{MiddlewareAuth, MiddlewareAuthBasic, MiddlewareStartSession, MiddlewareThrottle} {
		r.AliasMiddleware(n, recorder(&log, n))
	}
	// auth.basic shares the auth priority level, so it is not moved above auth.
	r.Get("x", text("")).Middleware(MiddlewareThrottle+":60,1", MiddlewareAuthBasic, MiddlewareAuth+":web", MiddlewareStartSession)
	serve(t, r, "GET", "/x")
	if got := strings.Join(log, " "); got != "start-session auth.basic auth:web throttle:60,1" {
		t.Errorf("got %q", got)
	}
	if groups := DefaultGroups(); len(groups["web"]) != 6 || len(groups["api"]) != 1 {
		t.Errorf("default groups = %v", groups)
	}
}

func TestMiddlewareGroupStruct(t *testing.T) {
	var log []string
	r := New()
	r.AliasMiddleware("auth", recorder(&log, "auth"))
	r.AliasMiddleware("guest", recorder(&log, "guest"))
	r.Group(func(r *Router) {
		r.Get("a", text(""))
		r.Group(func(r *Router) {
			r.Get("b", text(""))
		}, WithoutMiddleware("auth"), Middleware("guest"))
	}, Middleware("auth"))
	serve(t, r, "GET", "/a")
	serve(t, r, "GET", "/b")
	if got := strings.Join(log, " "); got != "auth guest" {
		t.Errorf("got %q", got)
	}
}

func TestPanicsOnInvalidEntries(t *testing.T) {
	r := New()
	for name, fn := range map[string]func(){
		"group":   func() { r.MiddlewareGroup("x", 1) },
		"use":     func() { r.Use(1.5) },
		"prepend": func() { r.PrependToGroup("x", true) },
		"append":  func() { r.AppendToGroup("x", true) },
		"option":  func() { Middleware(1) },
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

func TestTerminableMiddleware(t *testing.T) {
	// Source: the terminable middleware contract (terminate runs after the response).
	var order []string
	r := New()
	r.AliasMiddleware("term", func([]string) http.Middleware {
		return Terminable(func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error { order = append(order, "handle"); return next(c) }
		}, func(c *http.Ctx) { order = append(order, fmt.Sprintf("terminate %d", c.W.Status())) })
	})
	r.AliasMiddleware("passthrough", func([]string) http.Middleware {
		return Terminable(nil, func(*http.Ctx) { order = append(order, "second") })
	})
	r.Get("/", func(c *http.Ctx) error { order = append(order, "route"); return c.String(201, "ok") }).Middleware("term", "passthrough")
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	want := []string{"handle", "route", "terminate 201", "second"}
	if !slices.Equal(order, want) || w.Code != 201 || !w.Flushed {
		t.Errorf("order = %v flushed=%v, want %v", order, w.Flushed, want)
	}
}

func TestResolveMiddleware(t *testing.T) {
	var log []string
	r := New()
	r.SetPriority([]string{"session", "auth"})
	for _, n := range []string{"session", "auth", "csrf"} {
		r.AliasMiddleware(n, recorder(&log, n))
	}
	r.MiddlewareGroup("web", "csrf", "session")
	r.MiddlewareGroup("loop", "loop")
	if _, err := r.ResolveMiddleware("loop"); err == nil {
		t.Error("a self-referencing group resolved")
	}
	mw, err := r.ResolveMiddleware("auth", "web", "session")
	if err != nil {
		t.Fatal(err)
	}
	r.Get("x", text("x")).Middleware(mw)
	serve(t, r, "GET", "/x")
	if got := strings.Join(log, " "); got != "session auth csrf" {
		t.Errorf("order = %q", got)
	}

	if _, err := r.ResolveMiddleware("missing"); err == nil {
		t.Error("an unknown alias resolved")
	}
}
