package routing

import (
	stderrors "errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	stdhttp "net/http"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
)

// httpKit is package http's request plumbing (internal/httpkit).
var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// table is the compiled matching structure.
type table struct {
	domains []*domainTree
	root    *node
	custom  []string // non-standard methods in use, for the Allow header
}

type domainTree struct {
	pattern string
	re      *regexp.Regexp // nil for a static domain
	names   []string
	root    *node
}

func (d *domainTree) match(host string) ([]string, bool) {
	if d.re == nil {
		return nil, strings.EqualFold(d.pattern, host)
	}
	sub := d.re.FindStringSubmatch(host)
	if sub == nil {
		return nil, false
	}
	return sub[1:], true
}

// Compile validates the routes, composes their middleware and builds the
// matching tree. It must be called after all routes are registered and
// before serving; ServeHTTP calls it on first use if needed. Calling it
// again is a no-op.
func (r *Router) Compile() error {
	if r.compiled {
		return nil
	}
	r.materialize()

	var errs []error
	r.byName = make(map[string]*Route, len(r.routes))
	for _, rt := range r.routes {
		if rt.name == "" {
			continue
		}
		if prev, dup := r.byName[rt.name]; dup && !slices.Equal(prev.methods, rt.methods) || dup && prev.uri != rt.uri {
			errs = append(errs, fmt.Errorf("routing: route name %q is used by both %s and %s", rt.name, prev.URI(), rt.URI()))
		}
		r.byName[rt.name] = rt
	}

	t := table{root: &node{}}
	domains := map[string]*domainTree{}
	for _, rt := range r.routes {
		if err := r.compileRoute(rt); err != nil {
			errs = append(errs, err)
			continue
		}
		wheres := r.effectiveWheres(rt)
		segs, names, err := parseTemplate(rt.uri, wheres)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rt.params = names
		root := t.root
		if rt.domain != "" {
			d, ok := domains[rt.domain]
			if !ok {
				d, err = compileDomain(rt.domain, wheres)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				domains[rt.domain] = d
				t.domains = append(t.domains, d)
			}
			root = d.root
		}
		for _, v := range variants(segs) {
			root.insert(v, rt, rt.methods)
		}
		for _, m := range rt.methods {
			if methodIndex(m) == mCustom && !slices.Contains(t.custom, m) {
				t.custom = append(t.custom, m)
			}
		}
	}
	slices.Sort(t.custom)

	global, _, err := r.resolveList(r.global)
	if err != nil {
		errs = append(errs, err)
	}
	if err := stderrors.Join(errs...); err != nil {
		return err
	}
	r.table = t
	r.entry = compose(global, r.dispatch)
	r.compiled = true
	r.ready.Store(true)
	return nil
}

func (r *Router) resolveList(entries []any) ([]http.Middleware, []string, error) {
	list, err := r.expand(entries, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	return r.resolve(list)
}

func (r *Router) effectiveWheres(rt *Route) map[string]string {
	if len(r.patterns) == 0 {
		return rt.wheres
	}
	w := maps.Clone(r.patterns)
	maps.Copy(w, rt.wheres)
	return w
}

func (r *Router) compileRoute(rt *Route) error {
	list, err := r.gather(rt, nil)
	if err != nil {
		return fmt.Errorf("%w (route %s)", err, rt.URI())
	}
	mws, names, err := r.resolve(list)
	if err != nil {
		return fmt.Errorf("%w (route %s)", err, rt.URI())
	}
	rt.gathered = names
	rt.urlNames, rt.urlOptional = templateNames(rt.domain, rt.uri)
	rt.urlReady = true
	rt.chain = compose(mws, r.routeHandler(rt))
	rt.defaultList = rt.defaultList[:0]
	for _, k := range slices.Sorted(maps.Keys(rt.defaults)) {
		rt.defaultList = append(rt.defaultList, http.Param{Key: k, Value: rt.defaults[k]})
	}
	return nil
}

func compileDomain(pattern string, wheres map[string]string) (*domainTree, error) {
	d := &domainTree{pattern: pattern, root: &node{}}
	if !strings.ContainsRune(pattern, '{') {
		return d, nil
	}
	var b strings.Builder
	b.WriteString("(?is)^")
	rest := pattern
	for rest != "" {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			b.WriteString(regexp.QuoteMeta(rest))
			break
		}
		b.WriteString(regexp.QuoteMeta(rest[:open]))
		closing := strings.IndexByte(rest[open:], '}')
		if closing < 0 {
			return nil, fmt.Errorf("routing: invalid domain %q", pattern)
		}
		name := strings.TrimSuffix(rest[open+1:open+closing], "?")
		if !paramName.MatchString(name) {
			return nil, fmt.Errorf("routing: invalid parameter %q in domain %q", name, pattern)
		}
		src := wheres[name]
		if src == "" {
			src = `[^.]+`
		}
		b.WriteString("(" + src + ")")
		d.names = append(d.names, name)
		rest = rest[open+closing+1:]
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, fmt.Errorf("routing: invalid domain %q: %w", pattern, err)
	}
	if re.NumSubexp() != len(d.names) {
		return nil, fmt.Errorf("routing: domain %q constraints must not contain capturing groups", pattern)
	}
	d.re = re
	return d, nil
}

// ServeHTTP implements net/http.Handler.
func (r *Router) ServeHTTP(w stdhttp.ResponseWriter, req *stdhttp.Request) {
	c := httpKit.Acquire(w, req)
	r.Handle(c)
	httpKit.Finish(c)
	httpKit.Release(c)
}

// Handle dispatches a request whose Ctx was already acquired, for kernels
// that wrap the router. Errors are passed to the error handler.
func (r *Router) Handle(c *http.Ctx) {
	if !r.ready.Load() {
		r.mu.Lock()
		err := r.Compile()
		r.mu.Unlock()
		if err != nil {
			r.errorHandler(c, err)
			return
		}
	}
	entry := r.entry
	if r.skipping.Load() {
		if s := SkippedMiddleware(c.Context()); s != nil {
			h, err := r.entryFor(s)
			if err != nil {
				r.errorHandler(c, err)
				return
			}
			entry = h
		}
	}
	if err := entry(c); err != nil {
		r.errorHandler(c, err)
	}
}

// spoofMethod lets an HTML form, which can only send GET and POST, reach
// a PUT, PATCH or DELETE route: a POST request whose form has a _method
// field (the @method view directive writes it), or that carries an
// X-HTTP-Method-Override header, is handled as that method. It reports
// whether it changed the request's method.
//
// dispatch calls it only when no POST route matches the path, so a
// request that a POST route handles is never touched (its body is not
// read early); a path with both a POST route and a PUT, PATCH or DELETE
// route is therefore not reachable through spoofing. Other values are
// ignored, so a POST cannot become a method that skips CSRF protection.
func spoofMethod(c *http.Ctx) bool {
	if c.R.Method != stdhttp.MethodPost {
		return false
	}
	method := c.R.Header.Get("X-HTTP-Method-Override")
	if method == "" {
		ct := c.R.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "application/x-www-form-urlencoded") && !strings.HasPrefix(ct, "multipart/form-data") {
			return false
		}
		method = c.InputString("_method")
	}
	switch method = strings.ToUpper(method); method {
	case stdhttp.MethodPut, stdhttp.MethodPatch, stdhttp.MethodDelete:
		c.R.Method = method
		return true
	}
	return false
}

// dispatch matches the request and runs the route's handler chain.
func (r *Router) dispatch(c *http.Ctx) error { return r.dispatchSkip(c, nil) }

// dispatchSkip is dispatch for a request that skips the middleware in s
// (nil: none).
func (r *Router) dispatchSkip(c *http.Ctx, s *MiddlewareSkip) error {
	path := strings.Trim(c.R.URL.Path, "/")
	var m matcher
	m.setMethod(c.R.Method)

	if len(r.table.domains) > 0 {
		host := hostOnly(c.R.Host)
		for _, d := range r.table.domains {
			hostVals, ok := d.match(host)
			if !ok {
				continue
			}
			if e := d.root.match(path, 0, &m); e != nil {
				for i, name := range d.names {
					httpKit.AddParam(c, name, hostVals[i])
				}
				return r.run(c, e, &m, s)
			}
			m.n = 0
			m.more = m.more[:0]
		}
	}
	if e := r.table.root.match(path, 0, &m); e != nil {
		return r.run(c, e, &m, s)
	}
	if spoofMethod(c) {
		// The method is no longer POST, so this happens once.
		return r.dispatchSkip(c, s)
	}
	return r.noMatch(c, path)
}

func (r *Router) run(c *http.Ctx, e *endpoint, m *matcher, s *MiddlewareSkip) error {
	rt := e.route
	httpKit.SetRoute(c, rt)
	for i, name := range e.names {
		httpKit.AddParam(c, name, m.val(i))
	}
	for _, d := range rt.defaultList {
		if _, ok := c.LookupParam(d.Key); !ok {
			httpKit.AddParam(c, d.Key, d.Value)
		}
	}
	if s != nil {
		h, err := r.chainFor(rt, s)
		if err != nil {
			return err
		}
		return h(c)
	}
	return rt.chain(c)
}

// noMatch answers 405 (with Allow) when the path exists for other methods,
// 200 with Allow for an OPTIONS request, and 404 otherwise.
func (r *Router) noMatch(c *http.Ctx, path string) error {
	allowed := r.allowedMethods(hostOnly(c.R.Host), path)
	if len(allowed) == 0 {
		return errors.HTTP(stdhttp.StatusNotFound).Wrap(fmt.Errorf("the route %s could not be found", path))
	}
	allow := strings.Join(allowed, ",")
	if c.R.Method == stdhttp.MethodOptions {
		c.W.Header().Set("Allow", allow)
		c.W.WriteHeader(stdhttp.StatusOK)
		return nil
	}
	return errors.HTTP(stdhttp.StatusMethodNotAllowed).
		WithHeader("Allow", allow).
		Wrap(fmt.Errorf("the %s method is not supported for route %s; supported methods: %s", c.R.Method, path, allow))
}

// allowedMethods lists the methods whose routes match the path.
func (r *Router) allowedMethods(host, path string) []string {
	var out []string
	try := func(method string) {
		var m matcher
		m.setMethod(method)
		for _, d := range r.table.domains {
			if _, ok := d.match(host); ok && d.root.match(path, 0, &m) != nil {
				out = append(out, method)
				return
			}
			m.n = 0
			m.more = m.more[:0]
		}
		if r.table.root.match(path, 0, &m) != nil {
			out = append(out, method)
		}
	}
	for _, method := range canonicalMethods {
		try(method)
	}
	for _, method := range r.table.custom {
		try(method)
	}
	return out
}

func hostOnly(host string) string {
	if strings.HasPrefix(host, "[") {
		if i := strings.IndexByte(host, ']'); i >= 0 {
			return host[1:i]
		}
		return host
	}
	if i := strings.LastIndexByte(host, ':'); i >= 0 {
		return host[:i]
	}
	return host
}

func defaultErrorHandler(c *http.Ctx, err error) {
	if c.W.Written() {
		return
	}
	status := errors.StatusOf(err)
	msg := stdhttp.StatusText(status)
	if he, ok := errors.AsType[*errors.HTTPError](err); ok {
		for k, vs := range he.Headers {
			for _, v := range vs {
				c.W.Header().Add(k, v)
			}
		}
		msg = he.Error()
	}
	if msg == "" {
		msg = "HTTP error " + strconv.Itoa(status)
	}
	c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.W.WriteHeader(status)
	_, _ = c.W.WriteString(msg)
}

// redirectHandler returns the handler of a Redirect route.
func redirectHandler(destination string, status int) http.Handler {
	return func(c *http.Ctx) error {
		target, err := fillParams(destination, c)
		if err != nil {
			return err
		}
		c.W.Header().Set("Location", target)
		c.W.WriteHeader(status)
		return nil
	}
}

// fillParams replaces {name} and {name?} in a destination with the matched
// route parameters. A missing optional parameter is removed with its slash.
func fillParams(destination string, c *http.Ctx) (string, error) {
	if !strings.ContainsRune(destination, '{') {
		return destination, nil
	}
	var b strings.Builder
	rest := destination
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			b.WriteString(rest)
			break
		}
		closing := strings.IndexByte(rest[open:], '}')
		if closing < 0 {
			b.WriteString(rest)
			break
		}
		inner := rest[open+1 : open+closing]
		optional := strings.HasSuffix(inner, "?")
		name := strings.TrimSuffix(inner, "?")
		name, _, _ = strings.Cut(name, ":")
		v, ok := c.LookupParam(name)
		switch {
		case ok && v != "":
			b.WriteString(rest[:open])
			b.WriteString(v)
		case optional:
			b.WriteString(strings.TrimSuffix(rest[:open], "/"))
		default:
			return "", fmt.Errorf("routing: missing required parameter for redirect [URI: %s] [Missing parameter: %s]", destination, name)
		}
		rest = rest[open+closing+1:]
	}
	return b.String(), nil
}
