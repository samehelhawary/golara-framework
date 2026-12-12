package testing

import (
	"context"
	"fmt"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// memUsers is an in-memory user provider with plain-text passwords.
type memUsers struct{ users []*auth.GenericUser }

func (p *memUsers) RetrieveByID(_ context.Context, id any) (auth.Authenticatable, error) {
	for _, u := range p.users {
		if fmt.Sprint(u.AuthIdentifier()) == fmt.Sprint(id) {
			return u, nil
		}
	}
	return nil, nil
}

func (p *memUsers) RetrieveByToken(context.Context, any, string) (auth.Authenticatable, error) {
	return nil, nil
}

func (p *memUsers) UpdateRememberToken(context.Context, auth.Authenticatable, string) error {
	return nil
}

func (p *memUsers) RetrieveByCredentials(_ context.Context, c auth.Credentials) (auth.Authenticatable, error) {
	for _, u := range p.users {
		if v, _ := u.Get("email"); v == c["email"] {
			return u, nil
		}
	}
	return nil, nil
}

func (p *memUsers) ValidateCredentials(_ context.Context, u auth.Authenticatable, c auth.Credentials) (bool, error) {
	pw, _ := c.Password()
	return u.AuthPassword() == pw, nil
}

func (p *memUsers) RehashPasswordIfRequired(context.Context, auth.Authenticatable, auth.Credentials, bool) error {
	return nil
}

type otherUser struct{ *auth.GenericUser }

func authRoutes(r *routing.Router) {
	r.Post("/login", func(c *http.Ctx) error {
		ok, err := auth.Attempt(c, auth.Credentials{"email": c.InputString("email"), "password": c.InputString("password")}, false)
		if err != nil {
			return err
		}
		if !ok {
			return c.String(401, "bad")
		}
		return c.String(200, "in")
	}).Middleware("web")
	r.Post("/logout", func(c *http.Ctx) error {
		g, err := auth.Stateful(c)
		if err != nil {
			return err
		}
		if err := g.Logout(); err != nil {
			return err
		}
		return c.String(200, "out")
	}).Middleware("web")
	me := func(c *http.Ctx) error {
		u, err := auth.User(c)
		if err != nil {
			return err
		}
		if u == nil {
			return c.String(200, "guest")
		}
		return c.String(200, fmt.Sprint(u.AuthIdentifier()))
	}
	r.Get("/me", me).Middleware("web")
	r.Get("/api/me", func(c *http.Ctx) error {
		u, err := auth.User(c, "api")
		if err != nil || u == nil {
			return c.String(200, "guest")
		}
		return c.String(200, fmt.Sprint(u.AuthIdentifier()))
	})
}

func authTestApp(t *stdtesting.T) (*App, *memUsers) {
	users := &memUsers{users: []*auth.GenericUser{
		auth.NewGenericUser(map[string]any{"id": 1, "email": "taylor@example.com", "password": "secret"}),
		auth.NewGenericUser(map[string]any{"id": 2, "email": "abigail@example.com", "password": "other"}),
	}}
	app := NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(authRoutes)
	}, Config("app.key", testKey), Config("auth.timebox_duration", 0),
		Config("auth.providers", map[string]any{"users": map[string]any{"driver": "mem"}}),
		Config("auth.guards", map[string]any{
			"web": map[string]any{"driver": "session", "provider": "users"},
			"api": map[string]any{"driver": "token", "provider": "users"},
		}),
		Then(func(a *App) {
			a.Auth().Provider("mem", func(map[string]any) (auth.UserProvider, error) { return users, nil })
		}))
	return app, users
}

// Source: InteractsWithAuthenticationTest::testActingAsIsProperlyHandledForSessionAuth,
// testActingAsIsProperlyHandledForAuthViaRequest, testAssertAuthenticatedAs*.
func TestActingAs(t *stdtesting.T) {
	app, users := authTestApp(t)
	f := record(t)
	app.t = f

	f.expectPass(t, func() { app.AssertGuest().AssertGuest("api") })
	app.Get("/me").AssertContent("guest")

	app.ActingAs(users.users[1])
	f.expectPass(t, func() {
		app.Get("/me").AssertContent("2")
		app.AssertAuthenticated().AssertAuthenticatedAs(users.users[1]).AssertGuest("api")
	})
	f.expectFail(t, "identifier 2, not 1", func() { app.AssertAuthenticatedAs(users.users[0]) })
	f.expectFail(t, "is a *auth.GenericUser, not a testing.otherUser", func() {
		app.AssertAuthenticatedAs(otherUser{users.users[1]})
	})
	f.expectFail(t, "The user is authenticated", func() { app.AssertGuest() })

	app.Be(users.users[0], "api")
	f.expectPass(t, func() {
		app.Get("/api/me").AssertContent("1")
		app.AssertAuthenticatedAs(users.users[0], "api").AssertAuthenticatedAs(users.users[1], "web")
	})
	f.expectFail(t, "is not defined", func() { app.AssertAuthenticated("nope") })
}

// Source: InteractsWithAuthenticationTest::testAssertAuthenticated,
// testAssertGuest, testAssertCredentials, testAssertInvalidCredentials.
func TestSessionLoginThroughTheClient(t *stdtesting.T) {
	app, users := authTestApp(t)
	f := record(t)
	app.t = f

	f.expectPass(t, func() {
		app.AssertCredentials(auth.Credentials{"email": "taylor@example.com", "password": "secret"}).
			AssertInvalidCredentials(auth.Credentials{"email": "taylor@example.com", "password": "nope"}).
			AssertInvalidCredentials(auth.Credentials{"email": "nobody@example.com", "password": "secret"})
	})
	f.expectFail(t, "The given credentials are invalid.", func() {
		app.AssertCredentials(auth.Credentials{"email": "taylor@example.com", "password": "nope"})
	})
	f.expectFail(t, "The given credentials are valid.", func() {
		app.AssertInvalidCredentials(auth.Credentials{"email": "taylor@example.com", "password": "secret"})
	})

	f.expectFail(t, "The user is not authenticated", func() { app.AssertAuthenticated() })
	f.expectFail(t, "The current user is not authenticated.", func() { app.AssertAuthenticatedAs(users.users[0]) })
	app.Post("/login", map[string]any{"email": "taylor@example.com", "password": "secret"}).AssertOk()
	f.expectPass(t, func() {
		app.AssertAuthenticated().AssertAuthenticatedAs(users.users[0])
		app.Get("/me").AssertContent("1")
	})
	app.Post("/logout", nil).AssertOk()
	f.expectPass(t, func() {
		app.AssertGuest()
		app.Get("/me").AssertContent("guest")
	})
	f.expectFail(t, "resolve the auth guard", func() { app.AssertCredentials(auth.Credentials{}, "nope") })
}

// As the source framework's guards outlive a request, logging out after
// actingAs leaves the test a guest (Breeze's AuthenticationTest::
// test_users_can_logout).
func TestActingAsFollowsLogout(t *stdtesting.T) {
	app, users := authTestApp(t)
	app.ActingAs(users.users[0])
	app.Get("/me").AssertContent("1")
	app.Post("/logout", nil).AssertOk()
	app.AssertGuest()
	app.Get("/me").AssertContent("guest")

	// A guard that is not touched keeps its user.
	app.ActingAs(users.users[1], "api")
	app.ActingAs(users.users[0])
	app.Post("/logout", nil).AssertOk()
	app.Get("/me").AssertContent("guest")
	app.Get("/api/me").AssertContent("2")

	// Logging another user in replaces the acting user.
	app.ActingAs(users.users[1])
	app.Post("/login", map[string]any{"email": "taylor@example.com", "password": "secret"}).AssertOk()
	app.Get("/me").AssertContent("1")
}
