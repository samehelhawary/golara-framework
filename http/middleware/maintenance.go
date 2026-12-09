package middleware

import (
	"crypto/subtle"
	stdhttp "net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// MaintenanceOptions configures PreventRequestsDuringMaintenance.
type MaintenanceOptions struct {
	// Except lists path patterns that stay reachable during maintenance,
	// in addition to the Except list of the maintenance payload.
	Except []string
	// CookiePath and CookieDomain are used for the bypass cookie; the
	// session's path and domain are the usual choice. CookiePath
	// defaults to "/".
	CookiePath   string
	CookieDomain string
	// CookieTTL is the bypass cookie lifetime; it defaults to
	// maintenance.DefaultCookieTTL.
	CookieTTL time.Duration
	// Secure marks the bypass cookie Secure.
	Secure bool
	// CacheTTL is how long the maintenance state is cached, so a request
	// does not stat the maintenance file each time. It defaults to one
	// second, so "down" and "up" take effect within a second; a negative
	// value disables the cache.
	CacheTTL time.Duration
}

// maintenanceState is a cached result of Mode.Active and Mode.Data.
type maintenanceState struct {
	until  time.Time // monotonic
	active bool
	data   maintenance.Payload
	err    error
}

// PreventRequestsDuringMaintenance returns middleware that answers every
// request with the maintenance response while mode is active. Requests
// with a valid bypass cookie pass; visiting /{secret} sets that cookie.
func PreventRequestsDuringMaintenance(mode maintenance.Mode, o MaintenanceOptions) http.Middleware {
	except := normalizePaths(o.Except)
	if o.CookiePath == "" {
		o.CookiePath = "/"
	}
	if o.CookieTTL <= 0 {
		o.CookieTTL = maintenance.DefaultCookieTTL
	}
	if o.CacheTTL == 0 {
		o.CacheTTL = time.Second
	}
	var cache atomic.Pointer[maintenanceState]
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if matchesPath(c, except) {
				return next(c)
			}
			st := cache.Load()
			if st == nil || !time.Now().Before(st.until) {
				st = readMaintenance(c, mode, o.CacheTTL)
				if o.CacheTTL > 0 {
					cache.Store(st)
				}
			}
			if st.err != nil {
				return st.err
			}
			if !st.active {
				return next(c)
			}
			return maintenanceResponse(c, next, st.data, &o)
		}
	}
}

// readMaintenance reads the mode's state. Errors are not cached.
func readMaintenance(c *http.Ctx, mode maintenance.Mode, ttl time.Duration) *maintenanceState {
	st := &maintenanceState{until: time.Now().Add(ttl)}
	active, err := mode.Active(c)
	if err != nil {
		st.err, st.until = err, time.Time{}
		return st
	}
	if !active {
		return st
	}
	data, err := mode.Data(c)
	if err != nil {
		// The mode may have been switched off while it was read.
		if still, aerr := mode.Active(c); aerr == nil && !still {
			return st
		}
		st.err, st.until = err, time.Time{}
		return st
	}
	st.active, st.data = true, data
	return st
}

func maintenanceResponse(c *http.Ctx, next http.Handler, data maintenance.Payload, o *MaintenanceOptions) error {
	if len(data.Except) > 0 && matchesPath(c, normalizePaths(data.Except)) {
		return next(c)
	}
	now := chrono.Now(c)
	if data.Secret != nil && subtle.ConstantTimeCompare([]byte(*data.Secret), []byte(c.Path())) == 1 {
		name, value, expires := maintenance.BypassCookie(*data.Secret, now, o.CookieTTL)
		c.SetCookie(&stdhttp.Cookie{
			Name: name, Value: value, Expires: expires,
			Path: o.CookiePath, Domain: o.CookieDomain,
			Secure: o.Secure, HttpOnly: true, SameSite: stdhttp.SameSiteLaxMode,
		})
		return c.Redirect(stdhttp.StatusFound, intendedURL(c))
	}
	if data.Secret != nil {
		if v, ok := c.Cookie(maintenance.CookieName); ok && maintenance.ValidBypassCookie(v, *data.Secret, now) {
			return next(c)
		}
	}
	if data.Redirect != nil && !c.ExpectsJSON() {
		path := *data.Redirect
		if path != "/" {
			path = strings.Trim(path, "/")
		}
		if c.Path() != path {
			target := path
			if target != "/" {
				target = "/" + target
			}
			return c.Redirect(stdhttp.StatusFound, target)
		}
	}
	status := data.StatusCode()
	if data.Template != nil && !c.ExpectsJSON() {
		setMaintenanceHeaders(c.W.Header(), data)
		return c.HTML(status, *data.Template)
	}
	e := errors.HTTP(status, "Service Unavailable")
	e.Headers = stdhttp.Header{}
	setMaintenanceHeaders(e.Headers, data)
	if len(e.Headers) == 0 {
		e.Headers = nil
	}
	return e
}

// intendedURL returns the URL stored by the session as the intended
// destination, or "/".
func intendedURL(c *http.Ctx) string {
	if s := c.Session(); s != nil {
		if v, ok := s.Pull("url.intended"); ok {
			if u, ok := v.(string); ok && u != "" {
				return u
			}
		}
	}
	return "/"
}

func setMaintenanceHeaders(h stdhttp.Header, data maintenance.Payload) {
	if data.Retry != nil {
		if v := data.Retry.HeaderValue(); v != "" {
			h.Set("Retry-After", v)
		}
	}
	if data.Refresh != nil {
		h.Set("Refresh", strconv.Itoa(*data.Refresh))
	}
}
