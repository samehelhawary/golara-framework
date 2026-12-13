package routing

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/http"
)

// MiddlewareSkip is a set of middleware a request runs without: the
// source framework's withoutMiddleware for HTTP tests. Build it with
// SkipMiddleware; a router honours it once EnableMiddlewareSkipping
// was called.
type MiddlewareSkip struct {
	all   bool
	names []string // sorted, unique
	key   string
}

type skipKey struct{}

// SkipMiddleware returns a copy of ctx whose requests skip the named
// middleware, or every middleware (global and route) when no names are
// given. A name matches:
//   - a middleware alias, with or without parameters ("throttle" skips
//     "throttle:60,1");
//   - a middleware group, which skips the group's members ("web");
//   - a middleware function by its Go name, the last element of its
//     qualified name ("ValidatePathEncoding" matches
//     ".../middleware.ValidatePathEncoding.func1").
//
// It replaces any skip set ctx already carries. The router ignores it
// unless EnableMiddlewareSkipping was called, so production requests pay
// nothing for it.
func SkipMiddleware(ctx context.Context, names ...string) context.Context {
	s := &MiddlewareSkip{all: len(names) == 0}
	if !s.all {
		s.names = slices.Compact(slices.Sorted(slices.Values(names)))
		s.key = strings.Join(s.names, "\x00")
	} else {
		s.key = "*"
	}
	return context.WithValue(ctx, skipKey{}, s)
}

// SkippedMiddleware returns the skip set ctx carries, or nil.
func SkippedMiddleware(ctx context.Context) *MiddlewareSkip {
	s, _ := ctx.Value(skipKey{}).(*MiddlewareSkip)
	return s
}

// All reports whether every middleware is skipped.
func (s *MiddlewareSkip) All() bool { return s.all }

// Names returns the skipped names (nil when All).
func (s *MiddlewareSkip) Names() []string { return slices.Clone(s.names) }

// EnableMiddlewareSkipping makes the router honour SkipMiddleware in
// request contexts. The testing package's WithoutMiddleware calls it;
// applications do not need it. Until it is called the router does not look
// for a skip set, so serving costs nothing extra.
func (r *Router) EnableMiddlewareSkipping() { r.skipping.Store(true) }

// skipChains caches the handler chains built for skip sets.
type skipChains struct {
	mu     sync.Mutex
	global map[string]http.Handler    // skip key → global entry
	routes map[routeSkip]http.Handler // route + skip key → route chain
	sets   map[string]map[string]bool // skip key → expanded names
}

type routeSkip struct {
	rt  *Route
	key string
}

// expandSkip expands the skip names through the router's groups.
func (r *Router) expandSkip(s *MiddlewareSkip) map[string]bool {
	if set, ok := r.skip.sets[s.key]; ok {
		return set
	}
	set := make(map[string]bool, len(s.names))
	entries := make([]any, len(s.names))
	for i, n := range s.names {
		set[n] = true
		entries[i] = n
	}
	if list, err := r.expand(entries, nil, nil); err == nil {
		for _, e := range list {
			if n, ok := e.(string); ok {
				set[n] = true
				set[stripParams(n)] = true
			}
		}
	}
	if r.skip.sets == nil {
		r.skip.sets = map[string]map[string]bool{}
	}
	r.skip.sets[s.key] = set
	return set
}

// funcSuffix matches the suffixes the compiler adds to function names:
// ".func1" for a closure (".1" when its function was inlined) and "-fm"
// for a method value.
var funcSuffix = regexp.MustCompile(`(-fm|\.(func)?\d+)+$`)

// skipped reports whether entry is in the skip set.
func (r *Router) skipped(s *MiddlewareSkip, entry any) bool {
	if s.all {
		return true
	}
	set := r.expandSkip(s)
	if name, ok := entry.(string); ok {
		return set[name] || set[stripParams(name)]
	}
	m, ok := asMiddleware(entry)
	if !ok {
		return false
	}
	fn := funcSuffix.ReplaceAllString(funcName(m), "")
	if set[fn] {
		return true
	}
	if i := strings.LastIndexByte(fn, '.'); i >= 0 {
		return set[fn[i+1:]]
	}
	return false
}

func (r *Router) without(s *MiddlewareSkip, list []any) []any {
	return slices.DeleteFunc(slices.Clone(list), func(e any) bool { return r.skipped(s, e) })
}

// entryFor returns the global entry handler for a skip set: the global
// middleware without the skipped ones, then dispatch honouring the set.
func (r *Router) entryFor(s *MiddlewareSkip) (http.Handler, error) {
	r.skip.mu.Lock()
	defer r.skip.mu.Unlock()
	if h, ok := r.skip.global[s.key]; ok {
		return h, nil
	}
	list, err := r.expand(r.global, nil, nil)
	if err != nil {
		return nil, err
	}
	mws, _, err := r.resolve(r.without(s, list))
	if err != nil {
		return nil, err
	}
	h := compose(mws, func(c *http.Ctx) error { return r.dispatchSkip(c, s) })
	if r.skip.global == nil {
		r.skip.global = map[string]http.Handler{}
	}
	r.skip.global[s.key] = h
	return h, nil
}

// chainFor returns rt's handler chain without the skipped middleware.
func (r *Router) chainFor(rt *Route, s *MiddlewareSkip) (http.Handler, error) {
	r.skip.mu.Lock()
	defer r.skip.mu.Unlock()
	k := routeSkip{rt, s.key}
	if h, ok := r.skip.routes[k]; ok {
		return h, nil
	}
	list, err := r.gather(rt, nil)
	if err != nil {
		return nil, err
	}
	mws, _, err := r.resolve(r.without(s, list))
	if err != nil {
		return nil, err
	}
	h := compose(mws, r.routeHandler(rt))
	if r.skip.routes == nil {
		r.skip.routes = map[routeSkip]http.Handler{}
	}
	r.skip.routes[k] = h
	return h, nil
}
