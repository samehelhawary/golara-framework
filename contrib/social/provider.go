package social

import (
	"context"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/foundation"
)

// Provider installs the services in an application: it builds a Manager
// from the environment and the "social" configuration (ConfigFrom),
// binds it in the container and installs it with SetDefault.
//
//	foundation.Configure(...).WithProviders(social.Provider{})
type Provider struct {
	// Options are passed to New.
	Options []Option
}

// Register builds and installs the manager.
func (p Provider) Register(_ context.Context, app *foundation.App) error {
	var lookup Lookup
	if e := app.Env(); e != nil {
		lookup = e.Get // the process environment, then .env
	}
	m := New(ConfigFrom(app.Config(), lookup), p.Options...)
	container.Instance(app.Container(), m)
	SetDefault(m)
	return nil
}
