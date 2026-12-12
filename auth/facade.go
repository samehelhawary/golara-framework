package auth

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/http"
)

// ErrNoManager is returned by the package functions before an
// application installed its manager with SetDefault.
var ErrNoManager = errors.New("auth: no auth manager is installed (auth.SetDefault)")

var def atomic.Pointer[Manager]

// SetDefault installs the manager the package functions use; the
// application does it at boot. It is a package setting, not for parallel
// tests.
// It returns the previous default, so a test can put it back.
func SetDefault(m *Manager) *Manager { return def.Swap(m) }

// Default returns the installed manager, or nil.
func Default() *Manager { return def.Load() }

// GuardFor returns the request's guard named name (the default guard when
// omitted), from the installed manager: the source framework's
// Auth::guard().
func GuardFor(c *http.Ctx, name ...string) (Guard, error) {
	m := Default()
	if m == nil {
		return nil, ErrNoManager
	}
	return m.Guard(c, name...)
}

// User returns the request's authenticated user from the default guard,
// or nil: the source framework's Auth::user() and $request->user().
func User(c *http.Ctx, guard ...string) (Authenticatable, error) {
	g, err := GuardFor(c, guard...)
	if err != nil {
		return nil, err
	}
	return g.User()
}

// UserAs returns the request's authenticated user as T. ok is false for a
// guest and when the user is not a T; a Strata model wrapped by the
// provider is unwrapped with authprovider.ModelOf instead.
func UserAs[T any](c *http.Ctx, guard ...string) (T, bool) {
	var zero T
	u, err := User(c, guard...)
	if err != nil || u == nil {
		return zero, false
	}
	t, ok := u.(T)
	return t, ok
}

// CurrentUser returns the authenticated user of the request ctx belongs
// to, from the installed manager; nil outside requests.
func CurrentUser(ctx context.Context) (Authenticatable, error) {
	m := Default()
	if m == nil {
		return nil, nil
	}
	return m.UserFrom(ctx)
}

// Check reports whether the request is authenticated on the default
// guard: Auth::check().
func Check(c *http.Ctx, guard ...string) bool {
	g, err := GuardFor(c, guard...)
	return err == nil && g.Check()
}

// ID returns the authenticated user's identifier, or nil: Auth::id().
func ID(c *http.Ctx, guard ...string) any {
	g, err := GuardFor(c, guard...)
	if err != nil {
		return nil
	}
	return g.ID()
}

// Stateful returns the request's guard named name as a StatefulGuard; it
// fails for guards that cannot sign users in (token, request guards). Use
// it for Auth::login() and Auth::logout():
//
//	g, err := auth.Stateful(c)
//	err = g.Login(user, false)
func Stateful(c *http.Ctx, name ...string) (StatefulGuard, error) {
	g, err := GuardFor(c, name...)
	if err != nil {
		return nil, err
	}
	sg, ok := g.(StatefulGuard)
	if !ok {
		return nil, errors.New("auth: guard [" + g.Name() + "] cannot sign users in")
	}
	return sg, nil
}

// Attempt signs in with the credentials on the default guard:
// Auth::attempt().
func Attempt(c *http.Ctx, credentials Credentials, remember bool) (bool, error) {
	g, err := Stateful(c)
	if err != nil {
		return false, err
	}
	return g.Attempt(credentials, remember)
}
