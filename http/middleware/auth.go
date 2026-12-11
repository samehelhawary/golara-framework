package middleware

import (
	"crypto/subtle"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// RedirectFunc picks a redirect target for the request; "" leaves the
// default.
type RedirectFunc func(c *http.Ctx) string

// Authenticate is the "auth" middleware alias, the source framework's
// Authenticate: its parameters name the guards to try ("auth:api,web";
// the default guard without any). The first guard with a user becomes
// the request's default guard (Manager.ShouldUse). Otherwise it returns an
// *auth.AuthenticationError, which renders as 401 JSON or a redirect;
// guests is the source's redirectUsing callback and may be nil.
func Authenticate(m *auth.Manager, guests RedirectFunc) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		guards := params
		if len(guards) == 0 {
			guards = []string{""}
		}
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				for _, name := range guards {
					g, err := m.Guard(c, name)
					if err != nil {
						return err
					}
					u, err := g.User()
					if err != nil {
						return err
					}
					if u != nil {
						m.ShouldUse(c, g.Name())
						return next(c)
					}
				}
				e := &auth.AuthenticationError{Guards: guardNames(m, c, guards)}
				if !c.ExpectsJSON() && guests != nil {
					e.RedirectTo = guests(c)
				}
				return e
			}
		}
	}
}

func guardNames(m *auth.Manager, c *http.Ctx, guards []string) []string {
	out := make([]string, len(guards))
	for i, g := range guards {
		if g == "" {
			g = m.DefaultGuard(c)
		}
		out[i] = g
	}
	return out
}

// AuthenticateWithBasicAuth is the "auth.basic" middleware alias, the
// source framework's AuthenticateWithBasicAuth: "auth.basic:guard,field"
// signs in with the HTTP Basic credentials (field "email" by default) and
// returns a 401 asking for them when they are missing or wrong.
func AuthenticateWithBasicAuth(m *auth.Manager) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		guard, field := param(params, 0), param(params, 1)
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				g, err := m.Guard(c, guard)
				if err != nil {
					return err
				}
				b, ok := g.(auth.SupportsBasicAuth)
				if !ok {
					return errors.New("auth: guard [" + g.Name() + "] does not support HTTP Basic authentication")
				}
				if err := b.Basic(field, nil); err != nil {
					return err
				}
				return next(c)
			}
		}
	}
}

// RedirectIfAuthenticated is the "guest" middleware alias, the source
// framework's RedirectIfAuthenticated: when any of the guards in its
// parameters (the default guard without any) has a user, it redirects to
// users(c), or else to the "dashboard" or "home" route, a GET /dashboard
// or /home route of router, or "/".
func RedirectIfAuthenticated(m *auth.Manager, router *routing.Router, users RedirectFunc) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		guards := params
		if len(guards) == 0 {
			guards = []string{""}
		}
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				for _, name := range guards {
					g, err := m.Guard(c, name)
					if err != nil {
						return err
					}
					if g.Check() {
						return routing.Redirect(c).To(homeFor(c, router, users)).Send()
					}
				}
				return next(c)
			}
		}
	}
}

func homeFor(c *http.Ctx, router *routing.Router, users RedirectFunc) string {
	if users != nil {
		if to := users(c); to != "" {
			return to
		}
	}
	u := routing.URLFor(c)
	for _, name := range []string{"dashboard", "home"} {
		if s, err := u.Route(name); err == nil {
			return s
		}
	}
	if router != nil {
		for _, uri := range []string{"/dashboard", "/home"} {
			for _, rt := range router.Routes() {
				if rt.URI() == uri && hasMethod(rt.Methods(), stdhttp.MethodGet) {
					return uri
				}
			}
		}
	}
	return "/"
}

func hasMethod(methods []string, m string) bool {
	for _, x := range methods {
		if strings.EqualFold(x, m) {
			return true
		}
	}
	return false
}

// EnsureEmailIsVerified is the "verified" middleware alias, the source
// framework's EnsureEmailIsVerified: a guest, or a user implementing
// auth.MustVerifyEmail whose address is not verified, gets a 403 (JSON
// requests) or is redirected to the route its parameter names
// ("verification.notice" by default).
func EnsureEmailIsVerified(m *auth.Manager) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		route := param(params, 0)
		if route == "" {
			route = "verification.notice"
		}
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				u, err := m.User(c)
				if err != nil {
					return err
				}
				if u != nil {
					if mv, ok := u.(auth.MustVerifyEmail); !ok || mv.HasVerifiedEmail() {
						return next(c)
					}
				}
				if c.ExpectsJSON() {
					return errors.HTTP(stdhttp.StatusForbidden, "Your email address is not verified.")
				}
				target, err := routing.URLFor(c).Route(route)
				if err != nil {
					return err
				}
				return routing.Redirect(c).Guest(target).Send()
			}
		}
	}
}

// PasswordConfirmedKey is the session key holding the Unix time of the
// last password confirmation.
const PasswordConfirmedKey = "auth.password_confirmed_at"

// RequirePassword is the "password.confirm" middleware alias, the source
// framework's RequirePassword: when the password was last confirmed
// (session key auth.password_confirmed_at) longer ago than the timeout,
// it answers 423 to JSON requests and redirects others to the route its
// first parameter names ("password.confirm" by default). A second
// parameter overrides timeout, in seconds.
func RequirePassword(timeout time.Duration) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		route, limit := param(params, 0), timeout
		if s := param(params, 1); s != "" {
			if n, err := strconv.Atoi(s); err == nil {
				limit = time.Duration(n) * time.Second
			}
		}
		if limit <= 0 {
			limit = 10800 * time.Second
		}
		if route == "" {
			route = "password.confirm"
		}
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				if !shouldConfirmPassword(c, limit) {
					return next(c)
				}
				if c.ExpectsJSON() {
					return c.JSON(423, map[string]any{"message": "Password confirmation required."})
				}
				target, err := routing.URLFor(c).Route(route)
				if err != nil {
					return err
				}
				return routing.Redirect(c).Guest(target).Send()
			}
		}
	}
}

func shouldConfirmPassword(c *http.Ctx, limit time.Duration) bool {
	var at int64
	if s := c.Session(); s != nil {
		if v, ok := s.Get(PasswordConfirmedKey); ok {
			at = int64(toFloat(v))
		}
	}
	return chrono.Now(c).Unix()-at > int64(limit/time.Second)
}

// MarkPasswordConfirmed records that the user just confirmed their
// password, the source framework's $request->session()->passwordConfirmed().
func MarkPasswordConfirmed(c *http.Ctx) {
	if s := c.Session(); s != nil {
		s.Put(PasswordConfirmedKey, chrono.Now(c).Unix())
	}
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case string:
		f, _ := strconv.ParseFloat(n, 64)
		return f
	}
	return 0
}

// AuthenticateSession is the "auth.session" middleware alias, the source
// framework's AuthenticateSession: it signs the user out of this session
// when their password changed since they signed in (the password hash MAC
// in the session, or in the "remember me" cookie, no longer matches), so
// a password change or LogoutOtherDevices ends other sessions. guests
// picks the redirect of the resulting *auth.AuthenticationError.
func AuthenticateSession(m *auth.Manager, guests RedirectFunc) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			s := c.Session()
			if s == nil {
				return next(c)
			}
			g, err := m.Guard(c)
			if err != nil {
				return err
			}
			u, err := g.User()
			if err != nil {
				return err
			}
			if u == nil || u.AuthPassword() == "" {
				return next(c)
			}
			sg, _ := g.(*auth.SessionGuard)
			hashFor := func(pw string) string {
				if sg != nil {
					return sg.HashPasswordForCookie(pw)
				}
				return pw
			}
			valid := func(stored string) bool {
				return stored != "" && (constEqual(hashFor(u.AuthPassword()), stored) || constEqual(u.AuthPassword(), stored))
			}
			logout := func() error {
				if sg != nil {
					if err := sg.LogoutCurrentDevice(); err != nil {
						return err
					}
				}
				for k := range s.All() {
					s.Forget(k)
				}
				e := &auth.AuthenticationError{Guards: []string{m.DefaultGuard(c)}}
				if guests != nil {
					e.RedirectTo = guests(c)
				}
				return e
			}
			if sg != nil && sg.ViaRemember() {
				cookie, _ := c.Cookie(sg.RecallerName())
				if !valid(auth.NewRecaller(cookie).Hash()) {
					return logout()
				}
			}
			key := "password_hash_" + m.DefaultGuard(c)
			if !s.Has(key) {
				s.Put(key, hashFor(u.AuthPassword()))
			}
			stored, _ := s.Get(key)
			if str, _ := stored.(string); !valid(str) {
				return logout()
			}
			err = next(c)
			if cur, uerr := g.User(); uerr == nil && cur != nil {
				s.Put(key, hashFor(cur.AuthPassword()))
			}
			return err
		}
	}
}

func param(params []string, i int) string {
	if i < len(params) {
		return strings.TrimSpace(params[i])
	}
	return ""
}

func constEqual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
