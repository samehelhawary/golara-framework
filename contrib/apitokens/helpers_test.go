package apitokens_test

import (
	"context"
	"strconv"
	"sync"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/contrib/apitokens"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

const testKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func noEnv(string) (string, bool) { return "", false }

var registerMigrations = sync.OnceFunc(func() {
	migrate.Register("2026_01_01_000000_create_users_table",
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "users", func(t *schema.Blueprint) {
				t.ID()
				t.String("email").Unique()
				t.String("password")
				t.String("remember_token", 100).Nullable()
			})
		},
		func(ctx context.Context, s *schema.Builder) error { return s.DropIfExists(ctx, "users") })
	migrate.Register(apitokens.MigrationName, apitokens.CreateTable, apitokens.DropTable)
})

// routes are the API the tests call.
func routes(r *routing.Router) {
	// Issue a token for valid credentials.
	r.Post("/tokens", func(c *http.Ctx) error {
		g, err := auth.GuardFor(c, "tokens")
		if err != nil {
			return err
		}
		creds := auth.Credentials{"email": c.InputString("email"), "password": c.InputString("password")}
		u, err := g.Provider().RetrieveByCredentials(c, creds)
		if err != nil {
			return err
		}
		if u == nil {
			return errors.Abort(422, "The provided credentials are incorrect.")
		}
		if ok, err := g.Provider().ValidateCredentials(c, u, creds); err != nil || !ok {
			return errors.Abort(422, "The provided credentials are incorrect.")
		}
		nt, err := apitokens.CreateToken(c, u, c.InputString("device_name"), nil, apitokens.CreateOptions{})
		if err != nil {
			return err
		}
		return c.JSON(201, map[string]any{"token": nt.PlainText})
	})
	me := func(c *http.Ctx) error {
		u, err := auth.User(c)
		if err != nil {
			return err
		}
		out := map[string]any{"id": u.AuthIdentifier(), "can_read": apitokens.TokenCan(c, "posts:read")}
		if t, ok := apitokens.CurrentToken(c); ok {
			if tok, ok := t.(*apitokens.Token); ok {
				out["token"] = tok.Name
			} else {
				out["token"] = "transient"
			}
		}
		return c.JSON(200, out)
	}
	r.Get("/api/user", me).Middleware("auth:tokens")
	r.Get("/spa/user", me).Middleware("web", "auth:tokens")
	r.Get("/stateful/user", me).Middleware(apitokens.MiddlewareStateful, "auth:tokens")
	r.Get("/api/all", me).Middleware("auth:tokens", "abilities:posts:read,posts:write")
	r.Get("/api/any", me).Middleware("auth:tokens", "ability:posts:read,posts:write")
	r.Get("/api/abilities-only", me).Middleware("abilities:posts:read")
	r.Delete("/api/token", func(c *http.Ctx) error {
		ok, err := apitokens.RevokeCurrentToken(c)
		if err != nil {
			return err
		}
		return c.JSON(200, map[string]any{"revoked": ok})
	}).Middleware("auth:tokens")
}

// newApp boots an application on an in-memory SQLite database with the
// tokens installed, and two users.
func newApp(t *stdtesting.T, opts ...gtest.Option) *gtest.App {
	t.Helper()
	return newAppWith(t, apitokens.Provider{}, opts...)
}

// newAppWith is newApp with the given provider.
func newAppWith(t *stdtesting.T, provider apitokens.Provider, opts ...gtest.Option) *gtest.App {
	t.Helper()
	registerMigrations()
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).
			WithEnvLookup(noEnv).
			WithRouting(routes).
			WithProviders(provider).
			WithCommands(apitokens.Commands()...)
	}
	base := []gtest.Option{
		gtest.Config("app.key", testKey),
		gtest.Config("auth.timebox_duration", 0),
		gtest.Config("database.default", "sqlite"),
		gtest.Config("database.connections.sqlite.database", ":memory:"),
		gtest.Config("auth.providers", map[string]any{"users": map[string]any{"driver": "database", "table": "users"}}),
		gtest.RefreshDatabase(),
	}
	app := gtest.NewApp(t, build, append(base, opts...)...)
	t.Cleanup(func() { apitokens.SetDefault(nil) })
	for _, email := range []string{"taylor@example.com", "abigail@example.com"} {
		hashed, err := app.Hash().Make("secret")
		if err != nil {
			t.Fatal(err)
		}
		conn, err := app.DB().Connection()
		if err != nil {
			t.Fatal(err)
		}
		if err := query.Table(conn, "users").Insert(app.Context(), map[string]any{"email": email, "password": hashed}); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

// user returns the user with the id, as the provider loads it.
func user(t *stdtesting.T, app *gtest.App, id int64) auth.Authenticatable {
	t.Helper()
	p, err := app.Auth().CreateUserProvider("users")
	if err != nil {
		t.Fatal(err)
	}
	u, err := p.RetrieveByID(app.Context(), id)
	if err != nil || u == nil {
		t.Fatalf("user %d: %v %v", id, u, err)
	}
	return u
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
