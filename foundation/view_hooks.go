package foundation

import (
	"context"
	"os"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/katana"
)

// Views learn the environment (@env, @production) and resolve @inject
// from the application of their render context, else the default
// application: the request's container scope when there is one, else the
// application container.
func init() {
	katana.UseEnvironment(viewEnvironment)
	katana.UseResolver(viewResolver)
}

func viewEnvironment(ctx context.Context) string {
	if a := FromContext(ctx); a != nil && a.envName != "" {
		return a.envName
	}
	if e := os.Getenv("APP_ENV"); e != "" {
		return e
	}
	return "production"
}

func viewResolver(ctx context.Context) container.Resolver {
	if s, ok := container.ScopeFrom(ctx); ok {
		return s
	}
	if a := FromContext(ctx); a != nil && a.container != nil {
		return a.container
	}
	return nil
}
