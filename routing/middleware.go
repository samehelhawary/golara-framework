package routing

import (
	"fmt"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
)

// MiddlewareFactory builds a middleware from its parameters. For the entry
// "throttle:60,1" the factory registered as "throttle" receives
// ["60", "1"]. Factories run once per route, when the router is compiled.
type MiddlewareFactory func(params []string) http.Middleware

// Simple adapts a middleware that takes no parameters into a factory.
func Simple(m http.Middleware) MiddlewareFactory {
	return func([]string) http.Middleware { return m }
}

// Names of the framework's built-in middleware. The http/middleware package
// registers them under these aliases; they are used by the default groups
// and the default priority list.
const (
	MiddlewarePrecognitive  = "precognitive"
	MiddlewareEncryptCookie = "encrypt-cookies"
	MiddlewareQueuedCookies = "queued-cookies"
	MiddlewareStartSession  = "start-session"
	MiddlewareShareErrors   = "share-errors"
	MiddlewareCSRF          = "csrf"
	MiddlewareAuth          = "auth"
	MiddlewareAuthBasic     = "auth.basic"
	MiddlewareThrottle      = "throttle"
	MiddlewareAuthSession   = "auth.session"
	MiddlewareBindings      = "bindings"
	MiddlewareCan           = "can"
)

// DefaultPriority returns the source framework's middleware priority
// list, a new slice on every call. Entries separated by "|" share a
// priority level, which stands in for the source's interface-based
// matching (Authenticate and AuthenticateWithBasicAuth both implement
// AuthenticatesRequests).
func DefaultPriority() []string { return slices.Clone(defaultPriority) }

var defaultPriority = []string{
	MiddlewarePrecognitive,
	MiddlewareEncryptCookie,
	MiddlewareQueuedCookies,
	MiddlewareStartSession,
	MiddlewareShareErrors,
	MiddlewareAuth + "|" + MiddlewareAuthBasic,
	MiddlewareThrottle,
	MiddlewareAuthSession,
	MiddlewareBindings,
	MiddlewareCan,
}

// DefaultGroups returns the source framework's default "web" and "api"
// middleware groups, by alias name. The kernel registers them once the
// built-in middleware aliases exist.
func DefaultGroups() map[string][]any {
	return map[string][]any{
		"web": {MiddlewareEncryptCookie, MiddlewareQueuedCookies, MiddlewareStartSession, MiddlewareShareErrors, MiddlewareCSRF, MiddlewareBindings},
		"api": {MiddlewareBindings},
	}
}

// AliasMiddleware registers a middleware factory under a name.
func (r *Router) AliasMiddleware(name string, f MiddlewareFactory) *Router {
	r.mustNotBeCompiled()
	r.aliases[name] = f
	return r
}

// MiddlewareGroup defines a named group of middleware entries. Entries may
// be alias names, other group names, or http.Middleware values.
func (r *Router) MiddlewareGroup(name string, entries ...any) *Router {
	r.mustNotBeCompiled()
	mustValidEntries(entries)
	r.groups[name] = slices.Clone(entries)
	return r
}

// PrependToGroup adds an entry to the start of a group unless it is already
// in it.
func (r *Router) PrependToGroup(group string, entry any) *Router {
	r.mustNotBeCompiled()
	mustValidEntries([]any{entry})
	if !containsEntry(r.groups[group], entry) {
		r.groups[group] = append([]any{entry}, r.groups[group]...)
	}
	return r
}

// AppendToGroup adds an entry to the end of a group unless it is already in
// it.
func (r *Router) AppendToGroup(group string, entry any) *Router {
	r.mustNotBeCompiled()
	mustValidEntries([]any{entry})
	if !containsEntry(r.groups[group], entry) {
		r.groups[group] = append(r.groups[group], entry)
	}
	return r
}

// HasMiddlewareGroup reports whether a group with the name exists.
func (r *Router) HasMiddlewareGroup(name string) bool {
	_, ok := r.groups[name]
	return ok
}

// MiddlewareGroups returns a copy of the defined groups.
func (r *Router) MiddlewareGroups() map[string][]any {
	out := make(map[string][]any, len(r.groups))
	for k, v := range r.groups {
		out[k] = slices.Clone(v)
	}
	return out
}

// SetPriority replaces the middleware priority list. Route middleware that
// appear in the list are reordered to follow it; others keep their place.
// An entry may name several aliases separated by "|" to give them the same
// priority.
func (r *Router) SetPriority(priority []string) *Router {
	r.mustNotBeCompiled()
	r.priority = slices.Clone(priority)
	return r
}

// Priority returns the middleware priority list.
func (r *Router) Priority() []string { return slices.Clone(r.priority) }

// Use adds global middleware, which runs for every request before routing,
// including requests that match no route. Entries are not priority sorted.
func (r *Router) Use(entries ...any) *Router {
	r.mustNotBeCompiled()
	mustValidEntries(entries)
	r.global = append(r.global, entries...)
	return r
}

func mustValidEntries(entries []any) {
	for _, e := range entries {
		switch e.(type) {
		case string, http.Middleware, func(http.Handler) http.Handler:
		default:
			panic(fmt.Sprintf("routing: middleware entry must be a name or an http.Middleware, got %T", e))
		}
	}
}

func asMiddleware(e any) (http.Middleware, bool) {
	switch m := e.(type) {
	case http.Middleware:
		return m, true
	case func(http.Handler) http.Handler:
		return m, true
	}
	return nil, false
}

func containsEntry(list []any, entry any) bool {
	s, ok := entry.(string)
	if !ok {
		return false
	}
	for _, e := range list {
		if es, ok := e.(string); ok && es == s {
			return true
		}
	}
	return false
}

// stripParams returns the alias part of "name:params".
func stripParams(entry string) string {
	name, _, _ := strings.Cut(entry, ":")
	return name
}

// expand replaces group names with their entries, recursively, in order.
func (r *Router) expand(entries []any, visiting []string, out []any) ([]any, error) {
	for _, e := range entries {
		s, ok := e.(string)
		if !ok {
			out = append(out, e)
			continue
		}
		group, isGroup := r.groups[s]
		if !isGroup {
			out = append(out, s)
			continue
		}
		if slices.Contains(visiting, s) {
			return nil, fmt.Errorf("routing: [%s] middleware group is referencing itself", s)
		}
		var err error
		out, err = r.expand(group, append(visiting, s), out)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// gather computes a route's final middleware list: route entries (which
// already include group entries), groups expanded, excluded names removed,
// sorted by priority and deduplicated, as the source's
// Router::gatherRouteMiddleware and SortedMiddleware do.
func (r *Router) gather(rt *Route, extra []any) ([]any, error) {
	entries := append(slices.Clone(rt.middleware), extra...)
	list, err := r.expand(entries, nil, nil)
	if err != nil {
		return nil, err
	}
	if len(rt.excluded) > 0 {
		exAny := make([]any, len(rt.excluded))
		for i, e := range rt.excluded {
			exAny[i] = e
		}
		excludedList, err := r.expand(exAny, nil, nil)
		if err != nil {
			return nil, err
		}
		excluded := make(map[string]bool, len(excludedList))
		for _, e := range excludedList {
			if s, ok := e.(string); ok {
				excluded[s] = true
			}
		}
		list = slices.DeleteFunc(list, func(e any) bool {
			s, ok := e.(string)
			if !ok {
				return false
			}
			return excluded[s] || excluded[stripParams(s)]
		})
	}
	return sortMiddleware(r.priorityIndex(), list), nil
}

func (r *Router) priorityIndex() map[string]int {
	idx := make(map[string]int, len(r.priority))
	for i, level := range r.priority {
		for _, name := range strings.Split(level, "|") {
			if _, ok := idx[name]; !ok {
				idx[name] = i
			}
		}
	}
	return idx
}

// sortMiddleware is a port of the source's SortedMiddleware: it repeatedly
// moves the first entry found above a higher-priority one, then removes
// duplicates keeping the first occurrence. Entries that are not names never
// move.
func sortMiddleware(priority map[string]int, list []any) []any {
	for {
		moved := false
		lastIndex, lastPriority := 0, -1
		for i, e := range list {
			s, ok := e.(string)
			if !ok {
				continue
			}
			p, ok := priority[stripParams(s)]
			if !ok {
				continue
			}
			if lastPriority >= 0 && p < lastPriority {
				entry := list[i]
				list = slices.Delete(list, i, i+1)
				list = slices.Insert(list, lastIndex, entry)
				moved = true
				break
			}
			lastIndex, lastPriority = i, p
		}
		if !moved {
			break
		}
	}
	return uniqueMiddleware(list)
}

// uniqueMiddleware removes repeated names, keeping the first. Middleware
// values cannot be compared in Go, so they are always kept.
func uniqueMiddleware(list []any) []any {
	seen := make(map[string]bool, len(list))
	out := list[:0]
	for _, e := range list {
		if s, ok := e.(string); ok {
			if seen[s] {
				continue
			}
			seen[s] = true
		}
		out = append(out, e)
	}
	return out
}

// resolve turns sorted entries into middleware functions and their
// display names.
func (r *Router) resolve(list []any) ([]http.Middleware, []string, error) {
	mws := make([]http.Middleware, 0, len(list))
	names := make([]string, 0, len(list))
	for _, e := range list {
		if m, ok := asMiddleware(e); ok {
			mws = append(mws, m)
			names = append(names, funcName(m))
			continue
		}
		s := e.(string)
		name, params, _ := strings.Cut(s, ":")
		f, ok := r.aliases[name]
		if !ok {
			return nil, nil, fmt.Errorf("routing: middleware [%s] is not defined", s)
		}
		var args []string
		if params != "" {
			args = strings.Split(params, ",")
		}
		m := f(args)
		if m == nil {
			return nil, nil, fmt.Errorf("routing: middleware [%s] factory returned nil", s)
		}
		mws = append(mws, m)
		names = append(names, s)
	}
	return mws, names, nil
}

// ResolveMiddleware turns middleware entries (alias names with their
// parameters, group names and http.Middleware values) into one
// middleware, as a route with those entries would run them: groups
// expanded, sorted by priority, duplicates removed. A middleware that
// runs other middleware only for some requests resolves its list with
// it, once the aliases are registered.
func (r *Router) ResolveMiddleware(entries ...any) (http.Middleware, error) {
	mustValidEntries(entries)
	list, err := r.expand(entries, nil, nil)
	if err != nil {
		return nil, err
	}
	mws, _, err := r.resolve(sortMiddleware(r.priorityIndex(), list))
	if err != nil {
		return nil, err
	}
	return func(next http.Handler) http.Handler { return compose(mws, next) }, nil
}

// routeHandler returns rt's handler, wrapped to record where it returns an
// error when the router records error stacks (SetErrorStacks).
func (r *Router) routeHandler(rt *Route) http.Handler {
	if !r.errorStacks {
		return rt.handler
	}
	return recordReturns(rt.handler)
}

// recordReturns wraps h so an error it returns is recorded for the debug
// page with the handler and the stack of its caller. On a request that
// succeeds, the wrapper costs one function call and no allocation.
func recordReturns(h http.Handler) http.Handler {
	pc := funcPC(h)
	return func(c *http.Ctx) error {
		err := h(c)
		if err != nil {
			httpKit.RecordReturn(c, err, pc)
		}
		return err
	}
}

// compose wraps h with mws so mws[0] runs first.
func compose(mws []http.Middleware, h http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// Terminable builds a middleware with a terminate step, the equivalent of
// the source framework's terminable middleware: handle runs as normal
// middleware, and terminate runs after the response has been sent to the
// client (see http.Ctx.AfterResponse).
//
//	r.AliasMiddleware("metrics", func([]string) http.Middleware {
//		return routing.Terminable(nil, func(c *http.Ctx) { record(c.W.Status()) })
//	})
//
// A nil handle passes the request through unchanged.
func Terminable(handle http.Middleware, terminate func(c *http.Ctx)) http.Middleware {
	return func(next http.Handler) http.Handler {
		if handle != nil {
			next = handle(next)
		}
		return func(c *http.Ctx) error {
			c.AfterResponse(terminate)
			return next(c)
		}
	}
}
