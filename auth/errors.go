package auth

import (
	"errors"
	stdhttp "net/http"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// ErrNoSession is returned by the session guard when the request has no
// session: the "start-session" middleware (the "web" group) must run
// before it.
var ErrNoSession = errors.New("auth: the session guard needs a session, but the request has none (is the start-session middleware on this route?)")

// ErrPasswordMismatch is returned by LogoutOtherDevices when the password
// is wrong.
var ErrPasswordMismatch = errors.New("The given password does not match the current password.") //nolint:revive,staticcheck // the source framework's message, kept verbatim

// AuthenticationError is returned when a request needs an authenticated
// user and has none: the source framework's AuthenticationException. It
// renders as a 401 JSON response ({"message": "Unauthenticated."}) for
// requests that expect JSON, and otherwise as a redirect to RedirectTo,
// to the callback set with RedirectGuestsUsing (foundation's
// Middleware.RedirectGuestsTo), or to the "login" route, remembering
// the intended URL.
type AuthenticationError struct {
	// Message is "Unauthenticated." when empty.
	Message string
	// Guards are the guards that were checked.
	Guards []string
	// RedirectTo is where guests are sent; empty for the default.
	RedirectTo string
}

func (e *AuthenticationError) Error() string {
	if e.Message == "" {
		return "Unauthenticated."
	}
	return e.Message
}

// ShouldntReport keeps the error out of the logs, as the source
// framework's handler does for AuthenticationException.
func (e *AuthenticationError) ShouldntReport() {}

// StatusCode returns 401.
func (e *AuthenticationError) StatusCode() int { return stdhttp.StatusUnauthorized }

// redirectGuests is the source's AuthenticationException::redirectUsing.
var redirectGuests atomic.Pointer[func(c *http.Ctx) string]

// RedirectGuestsUsing sets the callback that picks where unauthenticated
// requests are redirected when the error has no RedirectTo, the source
// framework's AuthenticationException::redirectUsing. The application's
// middleware configuration (RedirectGuestsTo) calls it; it is a package
// setting, not for parallel tests.
func RedirectGuestsUsing(fn func(c *http.Ctx) string) {
	if fn == nil {
		redirectGuests.Store(nil)
		return
	}
	redirectGuests.Store(&fn)
}

// Target returns where the request is redirected: RedirectTo, then the
// RedirectGuestsUsing callback; "" when neither gives one.
func (e *AuthenticationError) Target(c *http.Ctx) string {
	if e.RedirectTo != "" {
		return e.RedirectTo
	}
	if fn := redirectGuests.Load(); fn != nil {
		return (*fn)(c)
	}
	return ""
}

// Render writes the response, the source framework's
// Handler::unauthenticated.
func (e *AuthenticationError) Render(c *http.Ctx) error {
	// JSON when the request expects it or the application's
	// ShouldRenderJSONWhen callback says so, as for every other error.
	if http.ErrorWantsJSON(c, e) {
		return c.JSON(stdhttp.StatusUnauthorized, map[string]any{"message": e.Error()})
	}
	r := routing.Redirect(c)
	target := e.Target(c)
	if target == "" {
		u, err := routing.URLFor(c).Route("login")
		if err != nil {
			return err
		}
		target = u
	}
	return r.Guest(target).Send()
}
