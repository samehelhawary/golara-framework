package testing

import (
	"context"
	"slices"

	"github.com/samehelhawary/golara-framework/routing"
)

// middlewareSkip mirrors the source framework's two switches: the
// "middleware.disable" flag (all) and the middleware bound to no-ops
// (names).
type middlewareSkip struct {
	all   bool
	names []string
}

// WithoutMiddleware makes later requests skip middleware, as the source
// framework's withoutMiddleware does: every middleware, global and route,
// when no names are given, or only the named ones. A name is a middleware
// alias ("auth", or "throttle" for "throttle:60,1"), a group ("web"
// skips its members), or the Go name of a middleware function
// ("ValidatePathEncoding"); see routing.SkipMiddleware.
func (a *App) WithoutMiddleware(names ...string) *App {
	s := a.middlewareSkip()
	if len(names) == 0 {
		s.all = true
		return a
	}
	for _, n := range names {
		if !slices.Contains(s.names, n) {
			s.names = append(s.names, n)
		}
	}
	return a
}

// WithMiddleware undoes WithoutMiddleware: with no names it clears the
// skip-everything switch, otherwise it re-enables the named middleware.
// As in the source framework, the two are separate: WithMiddleware()
// leaves middleware skipped by name skipped.
func (a *App) WithMiddleware(names ...string) *App {
	if a.skip == nil {
		return a
	}
	if len(names) == 0 {
		a.skip.all = false
		return a
	}
	a.skip.names = slices.DeleteFunc(a.skip.names, func(n string) bool { return slices.Contains(names, n) })
	return a
}

// middlewareSkip returns the skip state, enabling skipping on the
// application's router and adding the request hook the first time.
func (a *App) middlewareSkip() *middlewareSkip {
	if a.skip != nil {
		return a.skip
	}
	a.skip = &middlewareSkip{}
	a.Router().EnableMiddlewareSkipping()
	a.WithContext(func(ctx context.Context) context.Context {
		switch s := a.skip; {
		case s.all:
			return routing.SkipMiddleware(ctx)
		case len(s.names) > 0:
			return routing.SkipMiddleware(ctx, s.names...)
		}
		return ctx
	})
	return a.skip
}
