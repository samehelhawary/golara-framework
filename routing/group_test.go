package routing

import (
	"fmt"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func TestGroupMerging(t *testing.T) {
	// Source: RoutingRouteTest::testGroupMerging, testRouteGroupingPrefixWithAs,
	// testNestedRouteGroupingWithAs, testNestedRouteGroupingPrefixing
	r := New()
	var inner, outer, plain *Route
	r.Group(func(r *Router) {
		outer = r.Get("bar", text("")).As("bar")
		r.Group(func(r *Router) {
			inner = r.Get("baz", text("")).As("baz")
			plain = r.Get("plain", text(""))
		}, Prefix("/bar/"), As("bar."), Domain("api.test"), Where("x", "1"))
	}, Prefix("foo"), As("foo."), Domain("old.test"), Where("y", "2"), ScopeBindings())

	if outer.Name() != "foo.bar" || outer.URI() != "/foo/bar" || outer.DomainPattern() != "old.test" {
		t.Errorf("outer = %s %s %s", outer.Name(), outer.URI(), outer.DomainPattern())
	}
	if inner.Name() != "foo.bar.baz" || inner.URI() != "/foo/bar/baz" || inner.DomainPattern() != "api.test" {
		t.Errorf("inner = %s %s %s", inner.Name(), inner.URI(), inner.DomainPattern())
	}
	if w := inner.Wheres(); w["x"] != "1" || w["y"] != "2" || !inner.EnforcesScopedBindings() {
		t.Errorf("wheres = %v", w)
	}
	if plain.Name() != "" {
		t.Errorf("unnamed route in named group = %q", plain.Name())
	}

	// testNestedRouteGroupingWithAs: prefix "foo", nested prefix "foz" via
	// a registrar on a single route keeps the route's prefix first.
	r2 := New()
	var rt *Route
	r2.Group(func(r *Router) {
		rt = r.Prefix("foz").Get("bar/baz", text(""))
	}, Prefix("foo"))
	if rt.URI() != "/foz/foo/bar/baz" {
		t.Errorf("registrar route uri = %s", rt.URI())
	}
}

func TestRegistrar(t *testing.T) {
	var log []string
	r := New()
	r.AliasMiddleware("auth", recorder(&log, "auth"))
	r.Prefix("admin").Middleware("auth").As("admin.").Group(func(r *Router) {
		r.Get("users", text("users")).As("users")
	})
	home := r.As("home").Get("/", text("home"))
	r.Domain("{t}.app.test").Where("t", "[a-z]+").ScopeBindings().WithoutMiddleware("x").Group(func(r *Router) {
		r.Get("tenant", echoParams)
	})
	g := r.Middleware("auth")
	routes := []*Route{
		g.Post("p", text("")), g.Put("p", text("")), g.Patch("p", text("")), g.Delete("p", text("")),
		g.Options("p", text("")), g.Any("any", text("")), g.Match([]string{"get", "GET"}, "m", text("")),
	}
	r.Middleware("auth").Resource("photos", fullController{})
	r.Prefix("v1").APIResource("posts", fullController{})

	if home.Name() != "home" {
		t.Errorf("home name = %q", home.Name())
	}
	if rt, ok := r.ByName("admin.users"); !ok || rt.URI() != "/admin/users" {
		t.Errorf("admin.users = %v", rt)
	}
	if w := serve(t, r, "GET", "/admin/users"); w.Body.String() != "users" || fmt.Sprint(log) != "[auth]" {
		t.Errorf("admin users = %q %v", w.Body.String(), log)
	}
	if w := serve(t, r, "GET", "http://acme.app.test/tenant"); w.Body.String() != "t=acme" {
		t.Errorf("tenant = %q", w.Body.String())
	}
	if fmt.Sprint(routes[6].Methods()) != "[GET HEAD]" || len(routes[5].Methods()) != len(verbs) {
		t.Errorf("methods %v %v", routes[6].Methods(), routes[5].Methods())
	}
	if _, ok := r.ByName("photos.edit"); !ok {
		t.Error("registrar resource missing")
	}
	if rt, ok := r.ByName("posts.show"); !ok || rt.URI() != "/v1/posts/{post}" {
		t.Errorf("registrar api resource = %v", rt)
	}
}

// fullController implements every resource action.
type fullController struct{}

func (fullController) Index(c *http.Ctx) error   { return write(c, "index") }
func (fullController) Create(c *http.Ctx) error  { return write(c, "create") }
func (fullController) Store(c *http.Ctx) error   { return write(c, "store") }
func (fullController) Show(c *http.Ctx) error    { return write(c, "show") }
func (fullController) Edit(c *http.Ctx) error    { return write(c, "edit") }
func (fullController) Update(c *http.Ctx) error  { return write(c, "update") }
func (fullController) Destroy(c *http.Ctx) error { return write(c, "destroy") }

func write(c *http.Ctx, s string) error {
	_, err := c.W.WriteString(s)
	return err
}

// readOnly implements only index and show, and declares middleware.
type readOnly struct{}

func (readOnly) Index(c *http.Ctx) error { return write(c, "index") }
func (readOnly) Show(c *http.Ctx) error  { return write(c, "show") }
func (readOnly) Middleware() []ControllerMiddleware {
	return []ControllerMiddleware{
		{Middleware: "auth", Only: []string{"show"}},
		{Middleware: "log", Except: []string{"show"}},
	}
}

func routeTable(r *Router) []string {
	var out []string
	for _, rt := range r.Routes() {
		out = append(out, fmt.Sprintf("%s %s %s", rt.Methods()[0], rt.URI(), rt.Name()))
	}
	return out
}

func TestResourceRouting(t *testing.T) {
	// Source: RoutingRouteTest::testResourceRouting
	r := New()
	r.Resource("foo", fullController{})
	want := []string{
		"GET /foo foo.index",
		"GET /foo/create foo.create",
		"POST /foo foo.store",
		"GET /foo/{foo} foo.show",
		"GET /foo/{foo}/edit foo.edit",
		"PUT /foo/{foo} foo.update",
		"DELETE /foo/{foo} foo.destroy",
	}
	if got := routeTable(r); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}

	tests := []struct {
		name string
		reg  func(r *Router)
		want []string
	}{
		{"only", func(r *Router) { r.Resource("foo", fullController{}).Only("show", "destroy") },
			[]string{"GET /foo/{foo} foo.show", "DELETE /foo/{foo} foo.destroy"}},
		{"except", func(r *Router) {
			r.Resource("foo", fullController{}).Except("show", "destroy", "create", "edit", "update")
		},
			[]string{"GET /foo foo.index", "POST /foo foo.store"}},
		{"nested", func(r *Router) { r.Resource("foo-bars.foo-bazs", fullController{}).Only("show") },
			[]string{"GET /foo-bars/{foo_bar}/foo-bazs/{foo_baz} foo-bars.foo-bazs.show"}},
		{"parameters", func(r *Router) {
			r.Resource("foos.bars", fullController{}).Only("show").Parameters(map[string]string{"foos": "oof", "bars": "rab"})
		}, []string{"GET /foos/{oof}/bars/{rab} foos.bars.show"}},
		{"router parameters", func(r *Router) {
			r.ResourceParameters(map[string]string{"foos": "oof"})
			r.Resource("foos", fullController{}).Only("show")
		}, []string{"GET /foos/{oof} foos.show"}},
		{"verbs", func(r *Router) {
			r.ResourceVerbs(map[string]string{"create": "ajouter", "edit": "modifier"})
			r.Resource("foo", fullController{}).Only("create", "edit")
		}, []string{"GET /foo/ajouter foo.create", "GET /foo/{foo}/modifier foo.edit"}},
		{"names", func(r *Router) {
			r.Resource("foo", fullController{}).Only("index", "show").Names(map[string]string{"index": "foo"})
		}, []string{"GET /foo foo", "GET /foo/{foo} foo.show"}},
		{"base name and as", func(r *Router) {
			r.Resource("foo", fullController{}).Only("index").BaseName("bar").As("admin")
		}, []string{"GET /foo admin.bar.index"}},
		{"single name", func(r *Router) {
			r.Resource("foo", fullController{}).Only("show").Name("show", "x").Parameter("foo", "f")
		}, []string{"GET /foo/{f} x"}},
		{"controller subset", func(r *Router) { r.Resource("foo", readOnly{}) },
			[]string{"GET /foo foo.index", "GET /foo/{foo} foo.show"}},
		{"api", func(r *Router) { r.APIResource("foo", fullController{}) },
			[]string{"GET /foo foo.index", "POST /foo foo.store", "GET /foo/{foo} foo.show", "PUT /foo/{foo} foo.update", "DELETE /foo/{foo} foo.destroy"}},
		{"api only", func(r *Router) { r.APIResource("foo", fullController{}).Only("create", "index") },
			[]string{"GET /foo foo.index", "GET /foo/create foo.create"}},
		{"resources", func(r *Router) {
			for _, p := range r.Resources(map[string]any{"b": fullController{}, "a": fullController{}}) {
				p.Only("index")
			}
		}, []string{"GET /a a.index", "GET /b b.index"}},
		{"api resources", func(r *Router) {
			for _, p := range r.APIResources(map[string]any{"b": fullController{}, "a": fullController{}}) {
				p.Only("index")
			}
		}, []string{"GET /a a.index", "GET /b b.index"}},
		{"group prefix", func(r *Router) {
			r.Group(func(r *Router) { r.Resource("foo", fullController{}).Only("show") }, Prefix("admin"), As("admin."))
		}, []string{"GET /admin/foo/{foo} admin.foo.show"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New()
			tt.reg(r)
			got := routeTable(r)
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v\nwant %v", got, tt.want)
			}
		})
	}

	// "prefix/foo.bar": the prefix applies to the URI only.
	p := New()
	p.Resource("prefix/foo.bar", fullController{}).Only("index")
	if got := routeTable(p); fmt.Sprint(got) != "[GET /prefix/foo/{foo}/bar foo.bar.index]" {
		t.Errorf("prefixed = %v", got)
	}
}

func TestShallowResourceRouting(t *testing.T) {
	// Source: RoutingRouteTest::testShallowResourceRouting
	r := New()
	r.Resource("foo.bar", fullController{}).Shallow()
	want := []string{
		"GET /foo/{foo}/bar foo.bar.index",
		"GET /foo/{foo}/bar/create foo.bar.create",
		"POST /foo/{foo}/bar foo.bar.store",
		"GET /bar/{bar} bar.show",
		"GET /bar/{bar}/edit bar.edit",
		"PUT /bar/{bar} bar.update",
		"DELETE /bar/{bar} bar.destroy",
	}
	if got := routeTable(r); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestSingletonRouting(t *testing.T) {
	// Source: RouteSingletonTest
	tests := []struct {
		name string
		reg  func(r *Router)
		want []string
	}{
		{"singleton", func(r *Router) { r.Singleton("avatar", fullController{}) },
			[]string{"GET /avatar avatar.show", "GET /avatar/edit avatar.edit", "PUT /avatar avatar.update"}},
		{"creatable", func(r *Router) { r.Singleton("avatar", fullController{}).Creatable() },
			[]string{"GET /avatar avatar.show", "GET /avatar/edit avatar.edit", "PUT /avatar avatar.update",
				"GET /avatar/create avatar.create", "POST /avatar avatar.store", "DELETE /avatar avatar.destroy"}},
		{"destroyable", func(r *Router) { r.Singleton("avatar", fullController{}).Destroyable() },
			[]string{"GET /avatar avatar.show", "GET /avatar/edit avatar.edit", "PUT /avatar avatar.update", "DELETE /avatar avatar.destroy"}},
		{"api", func(r *Router) { r.APISingleton("avatar", fullController{}) },
			[]string{"GET /avatar avatar.show", "PUT /avatar avatar.update"}},
		{"api creatable", func(r *Router) { r.APISingleton("avatar", fullController{}).Creatable() },
			[]string{"GET /avatar avatar.show", "PUT /avatar avatar.update", "POST /avatar avatar.store", "DELETE /avatar avatar.destroy"}},
		{"nested", func(r *Router) { r.Singleton("videos.thumbnail", fullController{}).Only("show") },
			[]string{"GET /videos/{video}/thumbnail videos.thumbnail.show"}},
		{"nested shallow", func(r *Router) { r.Singleton("videos.thumbnail", fullController{}).Only("show", "update").Shallow() },
			[]string{"GET /videos/{video}/thumbnail videos.thumbnail.show", "PUT /thumbnail thumbnail.update"}},
		{"destroyable chained", func(r *Router) { r.Singleton("avatar", fullController{}).Destroyable().Except("edit") },
			[]string{"GET /avatar avatar.show", "PUT /avatar avatar.update", "DELETE /avatar avatar.destroy"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New()
			tt.reg(r)
			if got := routeTable(r); !slices.Equal(got, tt.want) {
				t.Errorf("got %v\nwant %v", got, tt.want)
			}
		})
	}
}

func TestResourceOptionsAndDispatch(t *testing.T) {
	var log []string
	r := New()
	r.AliasMiddleware("auth", recorder(&log, "auth"))
	r.AliasMiddleware("log", recorder(&log, "log"))
	r.AliasMiddleware("extra", recorder(&log, "extra"))
	r.Resource("users.posts", readOnly{}).
		Middleware("extra").WithoutMiddleware("log").Where("post", "[0-9]+").
		Scoped(map[string]string{"post": "slug"}).WithTrashed()
	r.Resource("photos", fullController{}).Only("show", "update").WithTrashed("update")

	if w := serve(t, r, "GET", "/users/1/posts/2"); w.Body.String() != "show" {
		t.Errorf("show = %q", w.Body.String())
	}
	if fmt.Sprint(log) != "[extra auth]" {
		t.Errorf("middleware = %v", log)
	}
	if w := serve(t, r, "GET", "/users/1/posts/x"); w.Code != 404 {
		t.Errorf("constraint = %d", w.Code)
	}
	show, _ := r.ByName("users.posts.show")
	idx, _ := r.ByName("users.posts.index")
	if show.BindingField("post") != "slug" || !show.AllowsTrashed() || idx.AllowsTrashed() || len(idx.BindingFields()) != 0 {
		t.Errorf("show fields=%v trashed=%v", show.BindingFields(), show.AllowsTrashed())
	}
	if show.Action() != "routing.readOnly@show" {
		t.Errorf("action = %q", show.Action())
	}
	upd, _ := r.ByName("photos.update")
	ph, _ := r.ByName("photos.show")
	if !upd.AllowsTrashed() || ph.AllowsTrashed() {
		t.Error("WithTrashed(update)")
	}
	if w := serve(t, r, "PATCH", "/photos/1"); w.Body.String() != "update" {
		t.Errorf("patch = %q", w.Body.String())
	}

	p := New().Resource("late", fullController{})
	p.Register()
	p.Register()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("changing a registered resource did not panic")
			}
		}()
		p.Only("index")
	}()
}

func TestResourceMiddlewareForSomeActions(t *testing.T) {
	var log []string
	r := New()
	r.AliasMiddleware("throttle", recorder(&log, "throttle"))
	r.AliasMiddleware("auth", recorder(&log, "auth"))
	r.Resource("tickets", fullController{}).
		Middleware("auth").
		MiddlewareFor("store", "throttle").
		WithoutMiddlewareFor([]string{"create", "store"}, "auth")

	for _, c := range []struct{ method, uri, want string }{
		{"GET", "/tickets", "[auth]"},
		{"GET", "/tickets/create", "[]"},
		{"POST", "/tickets", "[throttle]"},
		{"GET", "/tickets/1", "[auth]"},
	} {
		log = nil
		serve(t, r, c.method, c.uri)
		if got := fmt.Sprint(log); got != c.want {
			t.Errorf("%s %s: middleware %s, want %s", c.method, c.uri, got, c.want)
		}
	}

	defer func() {
		if recover() == nil {
			t.Error("MiddlewareFor with a number did not panic")
		}
	}()
	New().Resource("tickets", fullController{}).MiddlewareFor(1, "auth")
}
