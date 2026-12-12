package gate_test

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// Ported from tests/Auth/AuthorizeMiddlewareTest.php.

type post struct{ id string }

func success(c *http.Ctx) error {
	_, err := c.W.WriteString("success")
	return err
}

func canRouter(t *testing.T, g *gate.Gate, register func(r *routing.Router)) *routing.Router {
	t.Helper()
	r := routing.New()
	r.AliasMiddleware(routing.MiddlewareBindings, routing.Simple(routing.SubstituteBindings(r)))
	r.AliasMiddleware(routing.MiddlewareCan, gate.CanFactory(g))
	routing.RegisterBinding(r, "post", func(_ *http.Ctx, b routing.Binding) (*post, error) { return &post{id: b.Value}, nil })
	register(r)
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
	return r
}

func get(r stdhttp.Handler, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(stdhttp.MethodGet, target, nil))
	return w
}

func TestUsing(t *testing.T) {
	if got := gate.Using("ability", "model"); got != "can:ability,model" {
		t.Fatalf("Using = %q", got)
	}
	if got := gate.Using("ability", "model", "models.Comment"); got != "can:ability,model,models.Comment" {
		t.Fatalf("Using = %q", got)
	}
	if got := gate.Using("ability"); got != "can:ability" {
		t.Fatalf("Using = %q", got)
	}
}

func TestSimpleAbilityUnauthorized(t *testing.T) {
	g := basicGate(false)
	g.Define("view-dashboard", func(_ context.Context, _ any, args []any) (gate.Response, error) {
		if len(args) != 0 {
			t.Errorf("args = %v", args)
		}
		return gate.When(false), nil
	})
	r := canRouter(t, g, func(r *routing.Router) {
		r.Get("dashboard", success).Middleware("can:view-dashboard")
	})
	if w := get(r, "/dashboard"); w.Code != 403 || w.Body.String() == "success" {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
}

func TestSimpleAbilityAuthorized(t *testing.T) {
	g := basicGate(false).Define("view-dashboard", allow)
	r := canRouter(t, g, func(r *routing.Router) {
		r.Get("dashboard", success).Middleware(gate.Using("view-dashboard"))
	})
	if w := get(r, "/dashboard"); w.Code != 200 || w.Body.String() != "success" {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
}

func TestDenyAsNotFoundRendersStatus(t *testing.T) {
	g := basicGate(false).Define("secret", func(context.Context, any, []any) (gate.Response, error) {
		return gate.DenyAsNotFound(), nil
	})
	r := canRouter(t, g, func(r *routing.Router) { r.Get("secret", success).Middleware("can:secret") })
	if w := get(r, "/secret"); w.Code != 404 {
		t.Fatalf("got %d", w.Code)
	}
}

func paramIs(want any) gate.Callback {
	return func(_ context.Context, _ any, args []any) (gate.Response, error) {
		return gate.When(len(args) == 1 && args[0] == want), nil
	}
}

func TestSimpleAbilityWithStringParameter(t *testing.T) {
	g := basicGate(false).Define("view-dashboard", paramIs("some string"))
	r := canRouter(t, g, func(r *routing.Router) {
		r.Get("double", success).Middleware(`can:view-dashboard,"some string"`)
		r.Get("single", success).Middleware(`can:view-dashboard,'some string'`)
	})
	for _, p := range []string{"/double", "/single"} {
		if w := get(r, p); w.Body.String() != "success" {
			t.Fatalf("%s: got %d %q", p, w.Code, w.Body)
		}
	}
}

func TestSimpleAbilityWithNullParameter(t *testing.T) {
	g := basicGate(false).Define("view-dashboard", paramIs(nil))
	r := canRouter(t, g, func(r *routing.Router) { r.Get("dashboard", success).Middleware("can:view-dashboard,null") })
	if w := get(r, "/dashboard"); w.Body.String() != "success" {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
}

func TestSimpleAbilityWithOptionalParameter(t *testing.T) {
	g := basicGate(false).Define("view-comments", allow)
	r := canRouter(t, g, func(r *routing.Router) {
		r.Get("comments", success).Middleware(routing.MiddlewareBindings, "can:view-comments,post")
		r.Get("posts/{post}/comments", success).Middleware(routing.MiddlewareBindings, "can:view-comments,post")
	})
	for _, p := range []string{"/posts/1/comments", "/comments"} {
		if w := get(r, p); w.Body.String() != "success" {
			t.Fatalf("%s: got %d %q", p, w.Code, w.Body)
		}
	}
}

func TestSimpleAbilityWithStringParameterFromRouteParameter(t *testing.T) {
	g := basicGate(false).Define("view-dashboard", paramIs("true"))
	r := canRouter(t, g, func(r *routing.Router) {
		r.Get("dashboard/{route_parameter}", success).Middleware("can:view-dashboard,route_parameter")
	})
	if w := get(r, "/dashboard/true"); w.Body.String() != "success" {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
	if w := get(r, "/dashboard/false"); w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestSimpleAbilityWithStringParameter0FromRouteParameter(t *testing.T) {
	g := basicGate(false).Define("view-dashboard", paramIs("0"))
	r := canRouter(t, g, func(r *routing.Router) {
		r.Get("dashboard/{route_parameter}", success).Middleware("can:view-dashboard,route_parameter")
	})
	if w := get(r, "/dashboard/0"); w.Body.String() != "success" {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
}

func postPolicy(allowed bool) *policy {
	return &policy{methods: map[string]method{
		"create": {fn: func(_ context.Context, _ any, args []any) (gate.Response, error) {
			return gate.When(allowed && len(args) == 0), nil
		}},
		"edit": {fn: func(_ context.Context, _ any, args []any) (gate.Response, error) {
			p, ok := gate.Arg[*post](args, 0)
			return gate.When(allowed && ok && p.id == "1"), nil
		}},
	}}
}

func TestModelType(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		g := basicGate(false)
		gate.Policy[*post](g, postPolicy(allowed))
		r := canRouter(t, g, func(r *routing.Router) {
			r.Get("posts/create", success).Middleware("can:create,gate_test.post")
			r.Get("posts/create-ptr", success).Middleware("can:create,*gate_test.post")
		})
		for _, p := range []string{"/posts/create", "/posts/create-ptr"} {
			if w := get(r, p); (w.Body.String() == "success") != allowed {
				t.Fatalf("allowed %v %s: got %d %q", allowed, p, w.Code, w.Body)
			}
		}
	}
}

func TestModel(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		g := basicGate(false)
		gate.Policy[*post](g, postPolicy(allowed))
		r := canRouter(t, g, func(r *routing.Router) {
			r.Get("posts/{post}/edit", success).Middleware(routing.MiddlewareBindings, "can:edit,post")
		})
		if w := get(r, "/posts/1/edit"); (w.Body.String() == "success") != allowed {
			t.Fatalf("allowed %v: got %d %q", allowed, w.Code, w.Body)
		}
	}
}

func TestModelInstanceAsParameter(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*post](g, postPolicy(true))
	r := canRouter(t, g, func(r *routing.Router) {
		r.Get("posts/{id}", success).Middleware(func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				routing.SetModel(c, "post", &post{id: c.Param("id")})
				return next(c)
			}
		}, gate.Can(g, "edit", "post"))
	})
	if w := get(r, "/posts/1"); w.Body.String() != "success" {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
	if w := get(r, "/posts/2"); w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestCanUsesContextGate(t *testing.T) {
	g := basicGate(false).Define("x", allow)
	r := routing.New()
	r.Get("x", success).Middleware(gate.Can(nil, "x"))
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(stdhttp.MethodGet, "/x", nil)
	req = req.WithContext(gate.WithGate(req.Context(), g))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Body.String() != "success" {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
}

func TestCanFactoryNeedsAnAbility(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic")
		}
	}()
	gate.CanFactory(nil)(nil)
}
