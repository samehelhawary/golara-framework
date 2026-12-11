package testing

import (
	"context"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/session"
)

func (a *App) guardName(guard []string) string {
	if len(guard) > 0 && guard[0] != "" {
		return guard[0]
	}
	return a.Auth().DefaultDriver()
}

// ActingAs authenticates the test's later requests as user on the guard
// (the default guard when omitted), which becomes their default guard:
// the source framework's actingAs. The user is not written to the
// session; each request sets it on its guard.
func (a *App) ActingAs(user auth.Authenticatable, guard ...string) *App {
	name := a.guardName(guard)
	a.client.ctxFns = append(a.client.ctxFns, func(ctx context.Context) context.Context {
		return auth.WithActingAs(ctx, user, name)
	})
	return a
}

// Be is an alias of ActingAs.
func (a *App) Be(user auth.Authenticatable, guard ...string) *App { return a.ActingAs(user, guard...) }

// guard resolves the guard as the test's next request would see it: with
// the users given to ActingAs and the session and cookies the client
// holds. release frees the request it builds.
func (a *App) guard(guard []string) (auth.Guard, func(), error) {
	req := httptest.NewRequestWithContext(a.requestContext(), stdhttp.MethodGet, a.absoluteURL("/"), nil)
	a.addCookies(req)
	c := http.AcquireCtx(httptest.NewRecorder(), req)
	release := func() { http.ReleaseCtx(c) }
	if enc := a.encrypter(); enc != nil {
		c.SetCookieDecoder(func(name, raw string) (string, bool) {
			if v, ok := decryptCookie(enc, name, raw); ok {
				return v, true
			}
			return raw, true
		})
	}
	if err := a.loadSession(c); err != nil {
		release()
		return nil, nil, err
	}
	g, err := a.Auth().Guard(c, a.guardName(guard))
	if err != nil {
		release()
		return nil, nil, err
	}
	return g, release, nil
}

// loadSession starts, without saving, the session the client's cookie
// names, so session guards read the signed-in user.
func (a *App) loadSession(c *http.Ctx) error {
	mgr := a.Sessions()
	if mgr == nil {
		return nil
	}
	h, err := mgr.Handler()
	if err != nil {
		return err
	}
	if ch, ok := h.(*session.CookieHandler); ok {
		h = ch.ForRequest(c.Cookie)
	}
	id, _ := c.Cookie(mgr.Config().Cookie)
	st, err := mgr.BuildStore(h, id)
	if err != nil {
		return err
	}
	if err := st.Start(c); err != nil {
		return err
	}
	c.SetSession(st)
	return nil
}

func (a *App) authUser(guard []string) (auth.Authenticatable, bool) {
	a.t.Helper()
	g, release, err := a.guard(guard)
	if err != nil {
		a.t.Errorf("testing: resolve the auth guard: %v", err)
		return nil, false
	}
	defer release()
	u, err := g.User()
	if err != nil {
		a.t.Errorf("testing: resolve the authenticated user: %v", err)
		return nil, false
	}
	return u, u != nil
}

// IsAuthenticated reports whether the test's next request would be
// authenticated on the guard (the default guard when omitted).
func (a *App) IsAuthenticated(guard ...string) bool {
	a.t.Helper()
	_, ok := a.authUser(guard)
	return ok
}

// AssertAuthenticated asserts the user is authenticated on the guard: by
// ActingAs, or by the session or "remember me" cookie the client holds
// after signing in through the app.
func (a *App) AssertAuthenticated(guard ...string) *App {
	a.t.Helper()
	if !a.IsAuthenticated(guard...) {
		a.t.Errorf("The user is not authenticated")
	}
	return a
}

// AssertGuest asserts the user is not authenticated on the guard.
func (a *App) AssertGuest(guard ...string) *App {
	a.t.Helper()
	if a.IsAuthenticated(guard...) {
		a.t.Errorf("The user is authenticated")
	}
	return a
}

// AssertAuthenticatedAs asserts user is the authenticated user on the
// guard: the same type and identifier.
func (a *App) AssertAuthenticatedAs(user auth.Authenticatable, guard ...string) *App {
	a.t.Helper()
	got, ok := a.authUser(guard)
	if !ok {
		a.t.Errorf("The current user is not authenticated.")
		return a
	}
	if fmt.Sprintf("%T", got) != fmt.Sprintf("%T", user) {
		a.t.Errorf("The currently authenticated user is not who was expected: it is a %T, not a %T.", got, user)
		return a
	}
	if !sameValue(got.AuthIdentifier(), user.AuthIdentifier()) {
		a.t.Errorf("The currently authenticated user is not who was expected: identifier %v, not %v.", got.AuthIdentifier(), user.AuthIdentifier())
	}
	return a
}

func (a *App) credentialsValid(credentials auth.Credentials, guard []string) bool {
	a.t.Helper()
	g, release, err := a.guard(guard)
	if err != nil {
		a.t.Errorf("testing: resolve the auth guard: %v", err)
		return false
	}
	defer release()
	p := g.Provider()
	if p == nil {
		a.t.Errorf("testing: the guard has no user provider")
		return false
	}
	ctx := a.Context()
	u, err := p.RetrieveByCredentials(ctx, credentials)
	if err != nil || u == nil {
		return false
	}
	ok, err := p.ValidateCredentials(ctx, u, credentials)
	return err == nil && ok
}

// AssertCredentials asserts the credentials are valid for the guard's
// user provider.
func (a *App) AssertCredentials(credentials auth.Credentials, guard ...string) *App {
	a.t.Helper()
	if !a.credentialsValid(credentials, guard) {
		a.t.Errorf("The given credentials are invalid.")
	}
	return a
}

// AssertInvalidCredentials asserts the credentials are not valid for the
// guard's user provider.
func (a *App) AssertInvalidCredentials(credentials auth.Credentials, guard ...string) *App {
	a.t.Helper()
	if a.credentialsValid(credentials, guard) {
		a.t.Errorf("The given credentials are valid.")
	}
	return a
}
