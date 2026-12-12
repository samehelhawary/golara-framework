package foundation

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type gateUser struct{ admin bool }

type gatePost struct{ id string }

type gatePostPolicy struct{}

func (gatePostPolicy) GateHas(ability string) bool { return ability == "update" }
func (gatePostPolicy) GateBefore(context.Context, any, string, []any) (gate.Response, error) {
	return gate.Response{}, nil
}
func (gatePostPolicy) GateCall(_ context.Context, user any, _ string, args []any) (gate.Response, error) {
	p, ok := gate.Arg[*gatePost](args, 0)
	if !ok || user == nil {
		return gate.Response{}, nil
	}
	if p.id == "secret" {
		return gate.DenyAsNotFound(), nil
	}
	return gate.When(user.(*gateUser).admin), nil
}

func TestGateRegistered(t *testing.T) {
	ok := func(c *http.Ctx) error { return c.String(200, "ok") }
	app, _ := webApp(t, nil, func(r *routing.Router) {
		routing.RegisterBinding(r, "post", func(_ *http.Ctx, b routing.Binding) (*gatePost, error) { return &gatePost{id: b.Value}, nil })
		r.Get("dashboard", ok).Middleware("can:view-dashboard")
		r.Get("posts/{post}", ok).Middleware(routing.MiddlewareBindings, "can:update,post")
	})
	g := app.Gate()
	if g == nil || gate.Default() != g {
		t.Fatal("the application gate is not the default gate")
	}
	if got, err := container.Make[*gate.Gate](app.Container()); err != nil || got != g {
		t.Fatalf("container gate = %v, %v", got, err)
	}

	admin := true
	g.ResolveUsersUsing(func(context.Context) (any, error) { return &gateUser{admin: admin}, nil })
	g.Define("view-dashboard", gate.Func(func(_ context.Context, u *gateUser) gate.Response { return gate.When(u.admin) }))
	gate.Policy[*gatePost](g, gatePostPolicy{})

	var evaluated []string
	events.Listen(app.Events(), func(_ context.Context, e gate.Evaluated) error {
		evaluated = append(evaluated, e.Ability)
		return nil
	})

	serve := func(target string) int {
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, httptest.NewRequest(stdhttp.MethodGet, target, nil))
		return w.Code
	}
	if got := serve("/dashboard"); got != 200 {
		t.Fatalf("admin dashboard = %d", got)
	}
	if got := serve("/posts/1"); got != 200 {
		t.Fatalf("admin post = %d", got)
	}
	if got := serve("/posts/secret"); got != 404 {
		t.Fatalf("secret post = %d", got)
	}
	admin = false
	if got := serve("/dashboard"); got != 403 {
		t.Fatalf("user dashboard = %d", got)
	}
	if len(evaluated) != 4 {
		t.Fatalf("GateEvaluated for %v", evaluated)
	}
}

func TestGateViewAuth(t *testing.T) {
	app, _ := webApp(t, nil, func(*routing.Router) {})
	useViewAuthCheck(nil) // the auth services installed theirs at boot
	ctx := WithApp(context.Background(), app)
	var va viewAuth
	app.Gate().Define("x", func(context.Context, any, []any) (gate.Response, error) { return gate.When(true), nil }, gate.AllowGuests())
	if !va.Allows(ctx, "x") || va.Allows(ctx, "y") {
		t.Fatal("Allows uses the application gate")
	}
	if va.Check(ctx, "") {
		t.Fatal("a guest is authenticated")
	}
	app.Gate().ResolveUsersUsing(func(context.Context) (any, error) { return &gateUser{}, nil })
	if !va.Check(ctx, "") {
		t.Fatal("the gate's user is not authenticated")
	}

	t.Cleanup(func() { useViewAuthCheck(nil) })
	useViewAuthCheck(func(_ context.Context, guard string) bool { return guard == "admin" })
	if va.Check(ctx, "web") || !va.Check(ctx, "admin") {
		t.Fatal("the installed check is not used")
	}
	useViewAuthCheck(nil)
	if !va.Check(ctx, "") {
		t.Fatal("check not reset")
	}

	other := gate.New()
	if va.Allows(gate.WithGate(ctx, other), "x") {
		t.Fatal("the context gate is not used first")
	}
	// Without an application in the context: the default application's.
	if viewGate(context.Background()) != Default().Gate() {
		t.Fatal("default application gate")
	}
}
