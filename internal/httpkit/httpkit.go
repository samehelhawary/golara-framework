// Package httpkit gives the framework's own packages (routing, the HTTP
// middleware, foundation, testing) access to request plumbing that package
// http does not export: pooling a Ctx, recording route parameters and the
// matched route, attaching the session, trusted proxies and cookie codecs,
// and finishing a response. Applications never need it; their handlers
// receive a ready Ctx.
//
// Package http installs its Kit when it is initialised. A package that
// imports http loads it once, with http's types:
//
//	var kit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()
package httpkit

import (
	"fmt"
	stdhttp "net/http"
)

// Kit is the plumbing of package http, for a Ctx type C, a route type R and
// a session type S.
type Kit[C, R, S any] struct {
	// Acquire returns a pooled Ctx bound to w and r. Every Acquire must be
	// paired with Release.
	Acquire func(w stdhttp.ResponseWriter, r *stdhttp.Request) C
	// Release resets c and returns it to the pool.
	Release func(c C)
	// AddParam appends a matched route parameter.
	AddParam func(c C, key, value string)
	// ResetParams removes the route parameters of an abandoned match.
	ResetParams func(c C)
	// SetRoute records the matched route.
	SetRoute func(c C, r R)
	// SetSession attaches the request's session (nil detaches it).
	SetSession func(c C, s S)
	// SetTrustedProxy installs the function that decides whether the direct
	// peer is a trusted proxy, whose X-Forwarded-* headers are honoured.
	SetTrustedProxy func(c C, trusted func(ip string) bool)
	// SetCookieEncoder installs a transform for every outgoing cookie.
	SetCookieEncoder func(c C, enc func(ck *stdhttp.Cookie))
	// SetCookieDecoder installs the decoder of incoming cookie values;
	// returning false hides the cookie.
	SetCookieDecoder func(c C, dec func(name, raw string) (string, bool))
	// Finish completes the response: an empty 200 when the handler wrote
	// nothing, then the AfterResponse hooks.
	Finish func(c C)
	// RecordReturn records, for the debug page, that a route handler
	// returned err; handler is the handler's code pointer (0 when unknown).
	// The stack is captured from the caller of the function that calls
	// RecordReturn. The router calls it only in debug mode.
	RecordReturn func(c C, err error, handler uintptr)
}

var installed any

// Install records package http's Kit. Only package http calls it.
func Install[C, R, S any](k Kit[C, R, S]) { installed = k }

// Load returns the installed Kit. It panics when the type arguments do not
// match package http's types, which is a programming error.
func Load[C, R, S any]() Kit[C, R, S] {
	k, ok := installed.(Kit[C, R, S])
	if !ok {
		panic(fmt.Sprintf("httpkit: Load[%T]: package http installed %T", Kit[C, R, S]{}, installed))
	}
	return k
}

// ViewErrorsKey is the Ctx key (Set, Get) of the validation error bags
// views read with @error. The ShareErrorsFromSession middleware stores
// them; the value has a MessageBag(name string) katana.MessageBag method.
type ViewErrorsKey struct{}
