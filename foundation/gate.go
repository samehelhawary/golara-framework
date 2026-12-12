package foundation

import (
	"context"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/katana"
)

// Gate returns the application's authorization gate, the source
// framework's Gate facade root. Define abilities and register policies
// on it from a service provider:
//
//	g := app.Gate()
//	g.Define("view-dashboard", gate.Func(func(ctx context.Context, u *models.User) gate.Response {
//		return gate.When(u.IsAdmin)
//	}))
//	policies.RegisterPolicies(g) // written by golara gen policies
func (a *App) Gate() *gate.Gate { return a.gate }

// registerGate builds the gate, the source's AuthServiceProvider
// registerAccessGate. Its checks report gate.Evaluated to the
// application's dispatcher and errors to its handler. Users are guests
// until the authentication services point the gate at the current user
// (gate.ResolveUsersUsing).
func (a *App) registerGate() {
	g := gate.New().UseEvents(a.events)
	g.ReportErrorsUsing(func(ctx context.Context, err error) { a.handler.Report(ctx, err) })
	a.gate = g
	container.Instance(a.container, g)
	gate.SetDefault(g)
}

// Views answer @can/@cannot/@canany with the gate of their render
// context's application (else the default gate), and @auth/@guest with
// the authentication check installed by useViewAuthCheck, else with
// whether that gate has a user.
func init() { katana.UseAuth(viewAuth{}) }

var viewAuthCheck atomic.Pointer[func(ctx context.Context, guard string) bool]

// useViewAuthCheck sets how views answer @auth and @guest: the
// authentication services install their guard check.
func useViewAuthCheck(fn func(ctx context.Context, guard string) bool) {
	if fn == nil {
		viewAuthCheck.Store(nil)
		return
	}
	viewAuthCheck.Store(&fn)
}

type viewAuth struct{}

func viewGate(ctx context.Context) *gate.Gate {
	if g, ok := gate.FromContext(ctx); ok {
		return g
	}
	if a := FromContext(ctx); a != nil && a.gate != nil {
		return a.gate
	}
	return gate.Default()
}

func (viewAuth) Check(ctx context.Context, guard string) bool {
	if fn := viewAuthCheck.Load(); fn != nil {
		return (*fn)(ctx, guard)
	}
	u, err := viewGate(ctx).User(ctx)
	return err == nil && u != nil
}

func (viewAuth) Allows(ctx context.Context, ability string, args ...any) bool {
	return viewGate(ctx).Allows(ctx, ability, args...)
}
