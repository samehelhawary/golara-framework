package foundation

import (
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/katana"
)

type viewService struct{ name string }

func TestViewHooks(t *testing.T) {
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithEnvironment("staging").
		WithBindings(func(c *container.Container) {
			container.Singleton(c, func(container.Resolver) (*viewService, error) { return &viewService{"app"}, nil })
			container.Scoped(c, func(container.Resolver) (*int, error) { n := 7; return &n, nil })
		}))
	w := katana.NewWriter(WithApp(context.Background(), app))
	if !katana.Env(w, "staging") || katana.Env(w, "production") {
		t.Errorf("environment = %q", katana.Environment(w))
	}
	s, err := katana.Inject[*viewService](w)
	if err != nil || s.name != "app" {
		t.Fatalf("Inject = %v, %v", s, err)
	}
	// The request scope resolves scoped bindings.
	scope := app.Container().NewScope()
	defer scope.Close()
	n, err := katana.Inject[*int](katana.NewWriter(container.WithScope(context.Background(), scope)))
	if err != nil || *n != 7 {
		t.Fatalf("scoped Inject = %v, %v", n, err)
	}

	// Without an application: $APP_ENV, else production; no container.
	none := katana.NewWriter(WithApp(context.Background(), nil))
	t.Setenv("APP_ENV", "")
	if got := katana.Environment(none); got != "production" {
		t.Errorf("environment = %q", got)
	}
	t.Setenv("APP_ENV", "local")
	if got := katana.Environment(none); got != "local" {
		t.Errorf("environment = %q", got)
	}
	if _, err := katana.Inject[*viewService](none); !errors.Is(err, katana.ErrNoResolver) {
		t.Errorf("err = %v", err)
	}
}
