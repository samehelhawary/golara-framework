package http

// Session is the request's session as handlers and middleware see it. Only
// the session package implements it, and the StartSession middleware
// attaches it to the Ctx; http does not import session. The interface may
// gain methods in minor releases, so applications should use it, not
// implement it; tests that need a session can attach a real one with
// httptest.WithSession.
//
// Keys use dot notation, as in the source framework.
type Session interface {
	// ID returns the session ID.
	ID() string
	// Get returns the value for key.
	Get(key string) (any, bool)
	// Put stores a value.
	Put(key string, value any)
	// Has reports whether key is present and not nil.
	Has(key string) bool
	// Forget removes keys.
	Forget(keys ...string)
	// Pull returns the value for key and removes it.
	Pull(key string) (any, bool)
	// All returns a copy of all session data.
	All() map[string]any

	// Flash stores a value for the next request only.
	Flash(key string, value any)
	// Now stores a value for the current request only.
	Now(key string, value any)
	// Reflash keeps all flash data for another request.
	Reflash()
	// Keep keeps the given flash keys for another request.
	Keep(keys ...string)
	// FlashInput flashes the request input, for old().
	FlashInput(input map[string]any)
	// OldInput returns flashed input from the previous request.
	OldInput(key string) (any, bool)

	// Token returns the CSRF token.
	Token() string
	// RegenerateToken replaces the CSRF token.
	RegenerateToken()
	// Regenerate gives the session a new ID, keeping its data, and
	// replaces the CSRF token. Call it after login.
	Regenerate() error
	// RegenerateAndDestroy is Regenerate, removing the old session
	// record first.
	RegenerateAndDestroy() error
	// Invalidate removes all data and regenerates the ID.
	Invalidate() error

	// PreviousURL returns the URL of the previous request, for redirects back.
	PreviousURL() string
	// SetPreviousURL records the URL of the current request.
	SetPreviousURL(url string)
}

// setSession attaches the session to the Ctx. The StartSession middleware
// calls it.
func (c *Ctx) setSession(s Session) { c.session = s }

// Session returns the request's session, or nil when no session middleware
// ran for this route.
func (c *Ctx) Session() Session { return c.session }

// Old returns flashed input from the previous request, the equivalent of the
// source framework's old() helper. It returns def when there is no session
// or no such input.
func (c *Ctx) Old(key string, def ...any) any {
	if c.session != nil {
		if v, ok := c.session.OldInput(key); ok {
			return v
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}
