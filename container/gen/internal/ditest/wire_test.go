package ditest

import (
	"context"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

const testKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func noEnv(string) (string, bool) { return "", false }

func newApp(t *stdtesting.T, opts ...gtest.Option) *gtest.App {
	t.Helper()
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
			WithBindings(func(c *container.Container) {
				if err := RegisterDI(c); err != nil {
					t.Fatal(err)
				}
			}).
			WithRouting(func(r *routing.Router) {
				r.Get("/posts/{id}", (&PostController{Prefix: "> "}).ShowHandler()).Middleware("web")
			})
	}
	opts = append([]gtest.Option{
		gtest.Config("app.key", testKey), gtest.Config("app.name", "Wired"), gtest.Config("mail.from", "noreply@example.com"),
		gtest.Config("auth.providers", map[string]any{"users": map[string]any{"driver": "none"}}),
		gtest.Config("auth.guards", map[string]any{"web": map[string]any{"driver": "session", "provider": "users"}}),
		gtest.Then(func(a *gtest.App) {
			a.Auth().Provider("none", func(map[string]any) (auth.UserProvider, error) { return noUsers{}, nil })
		}),
	}, opts...)
	return gtest.NewApp(t, build, opts...)
}

func TestGeneratedWiring(t *stdtesting.T) {
	app := newApp(t)
	c := app.Container()

	m := gtest.Make[*Mailer](app)
	if m.From != "noreply@example.com" || m.Clock == nil {
		t.Errorf("mailer = %+v", m)
	}
	// Singletons are built once; the interface resolves the same mailer.
	if gtest.Make[*Clock](app) != m.Clock || gtest.Make[Sender](app) != Sender(m) {
		t.Errorf("singletons differ")
	}

	// Plain bindings are new every time.
	if a, b := gtest.Make[Counter](app), gtest.Make[Counter](app); a.ID == b.ID {
		t.Errorf("transient counters share id %d", a.ID)
	}

	// Scoped: one per scope.
	s1, s2 := c.NewScope(), c.NewScope()
	r1, err := container.Make[*Report](s1)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := container.Make[*Report](s1); again != r1 {
		t.Errorf("scoped report rebuilt in its scope")
	}
	if other, _ := container.Make[*Report](s2); other == r1 {
		t.Errorf("scopes share a report")
	}
	if r1.R == nil || r1.Counter.ID == 0 {
		t.Errorf("report = %+v", r1)
	}

	// Struct injection: by type, named, tagged, config with conversion, log.
	d := gtest.Make[*Dashboard](app)
	if d.Sender != Sender(m) || d.Alpha.Name != "alpha" || len(d.Plugins) != 2 || d.Name != "Wired" || d.Debug || d.Log == nil || d.Skipped != "" {
		t.Errorf("dashboard = %+v", d)
	}
	st := gtest.Make[*Storage](app)
	if st.Cache == nil || st.Disk == nil {
		t.Errorf("storage = %+v", st)
	}

	// env=local is not registered in the testing environment.
	if container.Has[*Debugger](c) {
		t.Errorf("debugger registered outside local")
	}
}

func TestEnvironmentConditionalBinding(t *stdtesting.T) {
	app := newApp(t, gtest.Environment("local"))
	if gtest.Make[*Debugger](app) == nil {
		t.Errorf("debugger missing in local")
	}
}

func TestGeneratedHandler(t *stdtesting.T) {
	app := newApp(t)
	app.Get("/posts/7").AssertUnauthorized()
	app.ActingAs(auth.NewGenericUser(map[string]any{"id": "taylor"}))
	app.Get("/posts/7").AssertOk().AssertContent("> noreply@example.com: 7 for taylor")
	app.Get("/posts/seven").AssertNotFound()
}

// noUsers is a user provider that finds no one: acting-as users come from
// the test.
type noUsers struct{}

func (noUsers) RetrieveByID(context.Context, any) (auth.Authenticatable, error) { return nil, nil }
func (noUsers) RetrieveByToken(context.Context, any, string) (auth.Authenticatable, error) {
	return nil, nil
}
func (noUsers) UpdateRememberToken(context.Context, auth.Authenticatable, string) error { return nil }
func (noUsers) RetrieveByCredentials(context.Context, auth.Credentials) (auth.Authenticatable, error) {
	return nil, nil
}
func (noUsers) ValidateCredentials(context.Context, auth.Authenticatable, auth.Credentials) (bool, error) {
	return false, nil
}
func (noUsers) RehashPasswordIfRequired(context.Context, auth.Authenticatable, auth.Credentials, bool) error {
	return nil
}

// Source: ContainerTest::testContainerBindingsTakePrecedence: a binding
// registered after RegisterDI replaces the generated one.
func TestLaterBindingsReplaceGeneratedOnes(t *stdtesting.T) {
	own := &Clock{N: -1}
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
			WithBindings(func(c *container.Container) {
				if err := RegisterDI(c); err != nil {
					t.Fatal(err)
				}
				container.Instance(c, own)
			})
	}
	app := gtest.NewApp(t, build, gtest.Config("app.key", testKey), gtest.Config("mail.from", "x@example.com"))
	if got, err := container.Make[*Clock](app.Container()); err != nil || got != own {
		t.Errorf("Make[*Clock] = %v, %v; want the later binding", got, err)
	}
}

// A plain binding of the package replaced after RegisterDI reaches the
// providers that depend on it: same-package dependencies are resolved
// through the container, not by calling the generated factory.
func TestLaterBindingsReachSamePackageDependents(t *stdtesting.T) {
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
			WithBindings(func(c *container.Container) {
				if err := RegisterDI(c); err != nil {
					t.Fatal(err)
				}
				container.Bind(c, func(container.Resolver) (Counter, error) { return Counter{ID: -7}, nil })
			})
	}
	app := gtest.NewApp(t, build, gtest.Config("app.key", testKey), gtest.Config("mail.from", "x@example.com"))
	s := app.Container().NewScope()
	t.Cleanup(func() { _ = s.Close() })
	r, err := container.Make[*Report](s)
	if err != nil || r.Counter.ID != -7 {
		t.Errorf("Report.Counter = %+v, %v; want the later binding", r, err)
	}
}
