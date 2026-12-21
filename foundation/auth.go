package foundation

import (
	"context"
	"errors"
	stdhttp "net/http"
	"strings"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/passwords"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/strata/authprovider"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
)

// authServices holds the auth manager and the password brokers.
type authServices struct {
	manager   *auth.Manager
	passwords *passwords.Manager
}

// Auth returns the auth manager, the source framework's AuthManager
// (Auth facade). Register Strata user models on it with AuthModel.
func (a *App) Auth() *auth.Manager {
	if a.auth == nil {
		return nil
	}
	return a.auth.manager
}

// Passwords returns the password broker manager, the source framework's
// PasswordBrokerManager (Password facade).
func (a *App) Passwords() *passwords.Manager {
	if a.auth == nil {
		return nil
	}
	return a.auth.passwords
}

// AuthModel registers the Strata model T as the user model named name,
// the "model" option of a "strata" (or "eloquent") user provider in
// config/auth ("User" in the default configuration):
//
//	foundation.AuthModel[*models.User](app, "User")
func AuthModel[T any](a *App, name string) {
	a.Auth().Model(name, func(h auth.Hasher) auth.UserProvider { return authprovider.New[T](h) })
}

// sessionUserID is the user_id the database session driver stores: the
// id of the user signed in on the request's default guard, nil for a
// guest, as the source framework's DatabaseSessionHandler stores
// Auth::id().
func (a *App) sessionUserID(ctx context.Context) any {
	m := a.Auth()
	if m == nil {
		return nil
	}
	c, ok := m.RequestFrom(ctx)
	if !ok {
		return nil
	}
	g, err := m.Guard(c)
	if err != nil {
		return nil
	}
	return g.ID()
}

var errNoHasher = errors.New("foundation: no password hasher is registered")

// registerAuth builds the auth manager and password brokers from the
// "auth" configuration, binds them, installs the manager for the auth
// package functions, and listens for auth.Registered to send the email
// verification notice, as the source framework's EventServiceProvider
// does.
func (a *App) registerAuth() {
	sess := a.sessions.Config()
	opts := []auth.Option{
		auth.WithHasher(func() (auth.Hasher, error) {
			if a.hash == nil {
				return nil, errNoHasher
			}
			return a.hash, nil
		}),
		auth.WithEvents(a.events),
		auth.WithCookieOptions(auth.CookieOptions{
			Path:     sess.Path,
			Domain:   sess.Domain,
			Secure:   sess.Secure,
			SameSite: sameSite(sess.SameSite),
		}),
	}
	if a.db != nil {
		opts = append(opts, auth.WithDatabase(a.db))
	}
	m := auth.NewManager(auth.ConfigFromRepository(a.config), opts...)
	pw := passwords.NewManager(m, func(store string) (passwords.CacheStore, error) {
		if a.cache == nil {
			return nil, errors.New("foundation: cache password brokers need the cache")
		}
		var names []string
		if store != "" {
			names = []string{store}
		}
		return a.cache.Repository(names...)
	})
	a.auth = &authServices{manager: m, passwords: pw}
	container.Instance(a.container, m)
	container.Instance(a.container, pw)
	auth.SetDefault(m)
	if a.events != nil {
		events.Listen(a.events, auth.SendEmailVerificationNotification)
	}
	// The gate checks the request's user; views answer @auth/@guest with
	// the guards.
	if a.gate != nil {
		a.gate.ResolveUsersUsing(func(ctx context.Context) (any, error) {
			u, err := m.UserFrom(ctx)
			if u == nil {
				return nil, err // an untyped nil: a guest
			}
			return u, err
		})
	}
	useViewAuthCheck(m.CheckFrom)
}

func sameSite(s string) stdhttp.SameSite {
	switch strings.ToLower(s) {
	case "lax":
		return stdhttp.SameSiteLaxMode
	case "strict":
		return stdhttp.SameSiteStrictMode
	case "none":
		return stdhttp.SameSiteNoneMode
	}
	return stdhttp.SameSiteDefaultMode
}

// authRedirects are the Middleware builder's redirect callbacks for the
// auth middleware.
type authRedirects struct {
	guests, users middleware.RedirectFunc
}

// RedirectGuestsTo sets where the "auth" and "auth.session" middleware
// send unauthenticated requests, the source framework's
// redirectGuestsTo (the "login" route by default).
func (m *Middleware) RedirectGuestsTo(fn func(c *http.Ctx) string) *Middleware {
	m.authRedirects.guests = fn
	return m
}

// RedirectUsersTo sets where the "guest" middleware sends authenticated
// requests, the source framework's redirectUsersTo (the "dashboard" or
// "home" route, else "/", by default).
func (m *Middleware) RedirectUsersTo(fn func(c *http.Ctx) string) *Middleware {
	m.authRedirects.users = fn
	return m
}

// RedirectTo sets both redirects, the source framework's redirectTo.
func (m *Middleware) RedirectTo(guests, users func(c *http.Ctx) string) *Middleware {
	return m.RedirectGuestsTo(guests).RedirectUsersTo(users)
}

// addAuthAliases adds the auth middleware aliases: auth, auth.basic,
// auth.session, guest, verified and password.confirm.
func (a *App) addAuthAliases(aliases map[string]routing.MiddlewareFactory, m *Middleware) {
	am := a.Auth()
	if am == nil {
		return
	}
	guests := m.authRedirects.guests
	auth.RedirectGuestsUsing(guests)
	aliases[routing.MiddlewareAuth] = middleware.Authenticate(am, guests)
	aliases[routing.MiddlewareAuthBasic] = middleware.AuthenticateWithBasicAuth(am)
	aliases[routing.MiddlewareAuthSession] = routing.Simple(middleware.AuthenticateSession(am, guests))
	aliases["guest"] = middleware.RedirectIfAuthenticated(am, a.router, m.authRedirects.users)
	aliases["verified"] = middleware.EnsureEmailIsVerified(am)
	aliases["password.confirm"] = middleware.RequirePassword(am.Config().PasswordTimeout)
}

// authCommands are the auth console commands.
func authCommands(a *App) []console.Command {
	return []console.Command{&clearResetsCommand{app: a}}
}

// clearResetsCommand is the source framework's auth:clear-resets.
type clearResetsCommand struct{ app *App }

func (*clearResetsCommand) Signature() string {
	return `auth:clear-resets
		{name? : The name of the password broker}`
}

func (*clearResetsCommand) Description() string { return "Flush expired password reset tokens" }

func (c *clearResetsCommand) Handle(ctx context.Context, io *console.IO) error {
	b, err := c.app.Passwords().Broker(io.Argument("name"))
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	if err := b.Repository().DeleteExpired(ctx); err != nil {
		return err
	}
	io.Components().Info("Expired password reset tokens cleared successfully.")
	return nil
}
