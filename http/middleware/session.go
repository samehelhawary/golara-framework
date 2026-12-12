package middleware

import (
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/internal/sessionkit"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// httpKit is package http's request plumbing (internal/httpkit).
var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// StartSessionOption configures StartSession.
type StartSessionOption func(*startSession)

type startSession struct {
	onError func(c *http.Ctx, err error)
}

// OnSessionSaveError sets the function that receives a session save error
// that happens while the response headers are being written, when it can
// no longer be returned from the middleware (for example the error of a
// response rendered from a handler error). The application kernel wires
// it to the exception reporter.
func OnSessionSaveError(fn func(c *http.Ctx, err error)) StartSessionOption {
	return func(s *startSession) { s.onError = fn }
}

// StartSession loads the request's session from mgr's driver, makes it
// available through http.Ctx.Session, runs the session garbage collection
// lottery and, just before the response headers are written, records the
// previous URL, adds the session cookie and saves the session. It is the
// source framework's StartSession middleware.
//
// The session is saved before the headers are sent even when the handler
// returns an error, so flash data written while rendering the error (a
// validation redirect, for example) is kept, as in the source. Session
// blocking (session.block) is not supported yet.
func StartSession(mgr *session.Manager, opts ...StartSessionOption) http.Middleware {
	o := startSession{onError: func(*http.Ctx, error) {}}
	for _, opt := range opts {
		opt(&o)
	}
	cfg := mgr.Config()
	persistent := !strings.EqualFold(cfg.Driver, "array")

	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			h, err := mgr.Handler()
			if err != nil {
				return err
			}
			var ch *session.CookieHandler
			if t, ok := h.(*session.CookieHandler); ok {
				ch = t.ForRequest(c.Cookie)
				h = ch
			}
			id, _ := c.Cookie(cfg.Cookie)
			st, err := mgr.BuildStore(h, id)
			if err != nil {
				return err
			}
			if err := st.Start(c); err != nil {
				return err
			}
			sessionkit.ApplyStart(c, st)
			httpKit.SetSession(c, st)
			if _, err := mgr.MaybeGC(c); err != nil {
				return err
			}

			done := false
			finish := func() error {
				if done {
					return nil
				}
				done = true
				storeCurrentURL(c, st)
				if persistent {
					exp := time.Time{}
					if !cfg.ExpireOnClose {
						exp = chrono.Now(c).Add(time.Duration(cfg.Lifetime) * time.Minute)
					}
					c.SetCookie(sessionCookie(cfg, st.Name(), st.ID(), exp, cfg.HTTPOnly))
				}
				err := st.Save(c)
				if err == nil {
					sessionkit.ApplySaved(c, st)
				}
				if ch != nil {
					for _, q := range ch.Queued() {
						c.SetCookie(queuedCookie(c, cfg, q))
					}
				}
				return err
			}
			c.W.BeforeWriteHeader(func() {
				if err := finish(); err != nil {
					o.onError(c, err)
				}
			})

			err = next(c)
			if err == nil && !c.W.Written() {
				return finish()
			}
			return err
		}
	}
}

// storeCurrentURL records the URL of a full-page GET request as the
// session's previous URL, as the source does.
func storeCurrentURL(c *http.Ctx, st *session.Store) {
	if c.Method() != stdhttp.MethodGet || c.Route() == nil ||
		c.IsAjax() || c.IsPrefetch() || c.IsPrecognitive() {
		return
	}
	st.SetPreviousURL(c.FullURL())
	st.SetPreviousRoute(c.Route().Name())
}

// sessionCookie builds a cookie with the session configuration's path,
// domain and flags. A zero expires makes a browser session cookie.
func sessionCookie(cfg session.Config, name, value string, expires time.Time, httpOnly bool) *stdhttp.Cookie {
	ck := &stdhttp.Cookie{
		Name:        name,
		Value:       value,
		Path:        cfg.Path,
		Domain:      cfg.Domain,
		Secure:      cfg.Secure,
		HttpOnly:    httpOnly,
		SameSite:    sameSite(cfg.SameSite),
		Partitioned: cfg.Partitioned,
	}
	if !expires.IsZero() {
		ck.Expires = expires.UTC()
	}
	return ck
}

func queuedCookie(c *http.Ctx, cfg session.Config, q session.QueuedCookie) *stdhttp.Cookie {
	switch {
	case q.Minutes < 0:
		ck := sessionCookie(cfg, q.Name, "", time.Time{}, true)
		ck.MaxAge = -1
		return ck
	case q.Minutes == 0:
		return sessionCookie(cfg, q.Name, q.Value, time.Time{}, true)
	default:
		return sessionCookie(cfg, q.Name, q.Value, chrono.Now(c).Add(time.Duration(q.Minutes)*time.Minute), true)
	}
}

func sameSite(s string) stdhttp.SameSite {
	switch strings.ToLower(s) {
	case "lax":
		return stdhttp.SameSiteLaxMode
	case "strict":
		return stdhttp.SameSiteStrictMode
	case "none":
		return stdhttp.SameSiteNoneMode
	default:
		return 0
	}
}
