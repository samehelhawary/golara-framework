package http

import "github.com/samehelhawary/golara-framework/katana"

// Ctx is the katana.Request of the views it renders: @csrf, @session,
// @error and old() read the request through it.
var _ katana.Request = (*Ctx)(nil)

// ViewErrorsKey is the Ctx key (Set, Get) of the validation error bags
// views read with @error. The ShareErrorsFromSession middleware stores
// them; the value implements [ViewErrors].
type ViewErrorsKey struct{}

// ViewErrors is the error bags stored under [ViewErrorsKey].
type ViewErrors interface {
	// MessageBag returns the named bag, nil when there is none.
	MessageBag(name string) katana.MessageBag
}

// CSRFToken returns the session's CSRF token (csrf_token()), "" without
// a session.
func (c *Ctx) CSRFToken() string {
	if c.session == nil {
		return ""
	}
	return c.session.Token()
}

// LookupSession returns the session value for key; false without a session
// or such a value.
func (c *Ctx) LookupSession(key string) (any, bool) {
	if c.session == nil {
		return nil, false
	}
	return c.session.Get(key)
}

// LookupOld returns the input flashed by the previous request; false
// without a session or such input. Old returns it with a default.
func (c *Ctx) LookupOld(key string) (any, bool) {
	if c.session == nil {
		return nil, false
	}
	return c.session.OldInput(key)
}

// ErrorBag returns the named validation error bag shared with views
// (see [ViewErrorsKey]), nil when there is none.
func (c *Ctx) ErrorBag(name string) katana.MessageBag {
	v, _ := c.Get(ViewErrorsKey{})
	if e, ok := v.(ViewErrors); ok {
		return e.MessageBag(name)
	}
	return nil
}
