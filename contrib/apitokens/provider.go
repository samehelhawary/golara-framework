package apitokens

import (
	"context"
	"errors"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/routing"
)

// Provider installs personal access tokens in an application: it builds
// the Manager from the "apitokens" configuration and the application's
// database, binds it in the container and installs it with SetDefault,
// registers the "tokens" guard driver on the auth manager, adds a guard
// named "tokens" ({"driver": "tokens"}) when the auth configuration has
// none, and registers the "abilities", "ability" and "stateful"
// middleware aliases.
// Errors of the last_used_at updates go to the exception handler.
//
//	foundation.Configure(...).WithProviders(apitokens.Provider{})
type Provider struct {
	// Options are passed to New after the provider's own.
	Options []Option
}

var _ foundation.Booter = Provider{}

// Register does nothing: the provider needs the auth manager and the
// router, which it uses in Boot.
func (Provider) Register(context.Context, *foundation.App) error { return nil }

// Boot installs the manager, the guard driver and the middleware aliases.
func (p Provider) Boot(_ context.Context, app *foundation.App) error {
	am := app.Auth()
	if am == nil || app.DB() == nil {
		return errors.New("apitokens: the application has no auth manager or database")
	}
	opts := append([]Option{WithReporter(app.Report)}, p.Options...)
	m := New(app.DB(), ConfigFromRepository(app.Config()), opts...)
	Register(am, m)
	// The source framework adds its guard to the auth configuration in
	// the same way. Boot runs before any request, so nothing reads the
	// map yet.
	if guards := am.Config().Guards; guards != nil {
		if _, ok := guards[GuardName]; !ok {
			guards[GuardName] = map[string]any{"driver": Driver}
		}
	}
	app.Router().AliasMiddleware(MiddlewareAbilities, CheckAbilities(am))
	app.Router().AliasMiddleware(MiddlewareAbility, CheckForAnyAbility(am))
	app.Router().AliasMiddleware(MiddlewareStateful, routing.Simple(EnsureFrontendRequestsAreStateful(m, app.Router())))
	container.Instance(app.Container(), m)
	SetDefault(m)
	return nil
}
