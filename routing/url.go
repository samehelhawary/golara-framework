package routing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/arr"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/omap"
)

// RouteKeyer is implemented by values, such as models, that can stand in
// for a route parameter. URL generation uses RouteKey as the parameter
// value; it is the source framework's UrlRoutable::getRouteKey.
type RouteKeyer interface {
	RouteKey() string
}

// RouteFielder is implemented by values that can give the value of a named
// field, for routes with binding fields such as {post:slug}. URL generation
// calls RouteField("slug") for such a parameter.
type RouteFielder interface {
	RouteField(field string) string
}

// KV is a named route parameter. Named parameters that are not part of the
// route become the query string, in the order given:
//
//	url.Route("posts.show", 42, routing.KV{"page", 2})
//
// Route parameters can also be passed as a map[string]any or
// map[string]string (added in sorted key order) or an *omap.Map[string, any]
// (added in its order). Any other value is a positional parameter.
type KV struct {
	Key   string
	Value any
}

// Encoded is a parameter value that is already URL-encoded. URL generation
// uses it as is instead of encoding it again in a path segment or as a
// positional query value, the source's EncodedParameter:
//
//	url.Route("search", routing.Encoded("q=000001"))
type Encoded string

// RouteNotFoundError is returned when no route has the requested name.
type RouteNotFoundError struct{ Name string }

func (e *RouteNotFoundError) Error() string { return "Route [" + e.Name + "] not defined." }

// URLGenerationError is returned when a route URL cannot be built, for
// example because a required parameter is missing.
type URLGenerationError struct{ Message string }

func (e *URLGenerationError) Error() string { return e.Message }

// ErrInvalidSignature is the 403 error for a missing or wrong URL
// signature, the source framework's InvalidSignatureException.
var ErrInvalidSignature error = errors.HTTP(403, "Invalid signature.")

// ErrSignatureExpired is the 403 error for a correctly signed URL whose
// expires time has passed. Its response is the same as
// ErrInvalidSignature's; errors.Is tells the two apart.
var ErrSignatureExpired error = errors.HTTP(403, "Invalid signature.")

// URLGenerator builds URLs to paths, assets and named routes, and signs
// and verifies signed URLs. One generator is shared by all requests; bind
// it to a request with For to get the request's scheme and host:
//
//	u := gen.For(c)
//	link, err := u.Route("posts.show", post)
//
// Configure it at boot; it is safe for concurrent use after that.
type URLGenerator struct {
	router      *Router
	forcedRoot  string
	defaultRoot string
	forceScheme string
	assetRoot   string
	keys        func() []string
	formatHost  func(root string, rt *Route) string
	formatPath  func(path string, rt *Route) string
	missing     func(name string, params []any, absolute bool) (string, bool)
	defaults    atomic.Pointer[map[string]string]
}

// URLOption configures a URLGenerator.
type URLOption func(*URLGenerator)

// WithRootURL forces the root URL ("https://example.com") of every
// generated URL, even during a request, whose scheme and host are then
// ignored: the source framework's URL::forceRootUrl. Use it behind a proxy
// that hides the public host. It is also the root used without a request.
// Set WithDefaultRoot instead to keep request-relative URLs.
func WithRootURL(root string) URLOption {
	return func(g *URLGenerator) { g.forcedRoot = strings.TrimRight(root, "/") }
}

// WithDefaultRoot sets the root used only outside a request (console
// commands, queued jobs), as the source framework does with app.url.
// During a request URLs keep the request's scheme and host. WithRootURL,
// when set, wins over it.
func WithDefaultRoot(root string) URLOption {
	return func(g *URLGenerator) { g.defaultRoot = strings.TrimRight(root, "/") }
}

// WithScheme forces the scheme, "http" or "https", of generated URLs.
func WithScheme(scheme string) URLOption {
	return func(g *URLGenerator) {
		if scheme != "" {
			g.forceScheme = strings.TrimSuffix(scheme, "://") + "://"
		}
	}
}

// WithAssetURL sets the root used for asset URLs, for example a CDN.
func WithAssetURL(root string) URLOption {
	return func(g *URLGenerator) { g.assetRoot = strings.TrimRight(root, "/") }
}

// WithKeys sets the keys that sign URLs. The first key signs; every key is
// accepted when verifying, so previous keys keep old links valid during key
// rotation.
func WithKeys(keys ...string) URLOption {
	k := slices.Clone(keys)
	return WithKeyResolver(func() []string { return k })
}

// WithKeyResolver sets a function that returns the signing keys, for keys
// read from configuration on use.
func WithKeyResolver(fn func() []string) URLOption {
	return func(g *URLGenerator) { g.keys = fn }
}

// WithHostFormatter sets a function that rewrites the root of every route
// URL, the source's formatHostUsing.
func WithHostFormatter(fn func(root string, rt *Route) string) URLOption {
	return func(g *URLGenerator) { g.formatHost = fn }
}

// WithPathFormatter sets a function that rewrites the path of every
// generated URL, the source's formatPathUsing.
func WithPathFormatter(fn func(path string, rt *Route) string) URLOption {
	return func(g *URLGenerator) { g.formatPath = fn }
}

// WithMissingRouteResolver sets a function that builds the URL for a route
// name that is not registered. Returning false reports the name as missing.
func WithMissingRouteResolver(fn func(name string, params []any, absolute bool) (string, bool)) URLOption {
	return func(g *URLGenerator) { g.missing = fn }
}

// NewURLGenerator returns a generator for the router's named routes. The
// router may be nil for a generator that only builds plain URLs.
func NewURLGenerator(router *Router, opts ...URLOption) *URLGenerator {
	g := &URLGenerator{router: router}
	for _, o := range opts {
		o(g)
	}
	return g
}

// With returns a copy of the generator with more options applied, for
// example a different key resolver.
func (g *URLGenerator) With(opts ...URLOption) *URLGenerator {
	n := &URLGenerator{
		router: g.router, forcedRoot: g.forcedRoot, defaultRoot: g.defaultRoot, forceScheme: g.forceScheme, assetRoot: g.assetRoot,
		keys: g.keys, formatHost: g.formatHost, formatPath: g.formatPath, missing: g.missing,
	}
	n.defaults.Store(g.defaults.Load())
	for _, o := range opts {
		o(n)
	}
	return n
}

// Defaults sets default values for route parameters, used by every request.
// For defaults that depend on the request, such as a locale, use
// URL.Defaults in a middleware instead.
func (g *URLGenerator) Defaults(values map[string]string) {
	for {
		old := g.defaults.Load()
		next := map[string]string{}
		if old != nil {
			maps.Copy(next, *old)
		}
		maps.Copy(next, values)
		if g.defaults.CompareAndSwap(old, &next) {
			return
		}
	}
}

// GetDefaults is DefaultValues.
//
// Deprecated: use DefaultValues. GetDefaults will be removed in 1.0.
func (g *URLGenerator) GetDefaults() map[string]string { return g.DefaultValues() }

// DefaultValues returns a copy of the generator-wide parameter defaults
// set with Defaults.
func (g *URLGenerator) DefaultValues() map[string]string {
	if d := g.defaults.Load(); d != nil {
		return maps.Clone(*d)
	}
	return map[string]string{}
}

// For binds the generator to a request. c may be nil, in which case the
// root URL given with WithRootURL is used ("http://localhost" without one).
func (g *URLGenerator) For(c *http.Ctx) URL { return URL{g: g, c: c} }

// URL is a URLGenerator bound to a request. It is a small value; get it
// with URLFor in a handler, or URLGenerator.For, whenever it is needed.
type URL struct {
	g *URLGenerator
	c *http.Ctx
}

type requestDefaultsKey struct{}

// Defaults sets parameter defaults for the rest of the current request,
// the source's URL::defaults called from a middleware.
func (u URL) Defaults(values map[string]string) {
	if u.c == nil {
		u.g.Defaults(values)
		return
	}
	next := map[string]string{}
	if v, ok := u.c.Get(requestDefaultsKey{}); ok {
		maps.Copy(next, v.(map[string]string))
	}
	maps.Copy(next, values)
	u.c.Set(requestDefaultsKey{}, next)
}

func (u URL) defaultFor(key string) (string, bool) {
	if u.c != nil {
		if v, ok := u.c.Get(requestDefaultsKey{}); ok {
			if d, ok := v.(map[string]string)[key]; ok {
				return d, true
			}
		}
	}
	if d := u.g.defaults.Load(); d != nil {
		v, ok := (*d)[key]
		return v, ok
	}
	return "", false
}

func (u URL) ctx() context.Context {
	if u.c != nil {
		return u.c
	}
	return context.Background()
}

// root returns the request root, "scheme://host[:port]".
func (u URL) root() string {
	if u.g.forcedRoot != "" {
		return u.g.forcedRoot
	}
	if u.c != nil {
		return u.c.Scheme() + "://" + u.c.HTTPHost()
	}
	if u.g.defaultRoot != "" {
		return u.g.defaultRoot
	}
	return "http://localhost"
}

// scheme returns "http://" or "https://". secure overrides it when not nil.
func (u URL) scheme(secure *bool) string {
	if secure != nil {
		if *secure {
			return "https://"
		}
		return "http://"
	}
	if u.g.forceScheme != "" {
		return u.g.forceScheme
	}
	if u.c != nil && u.g.forcedRoot == "" {
		return u.c.Scheme() + "://"
	}
	if strings.HasPrefix(u.root(), "https://") {
		return "https://"
	}
	return "http://"
}

func formatRoot(scheme, root string) string {
	start := "https://"
	if strings.HasPrefix(root, "http://") {
		start = "http://"
	}
	return strings.Replace(root, start, scheme, 1)
}

// format joins root and path the way the source's format() does.
func (u URL) format(root, path string, rt *Route) string {
	path = "/" + strings.Trim(path, "/")
	if u.g.formatHost != nil {
		root = u.g.formatHost(root, rt)
	}
	if u.g.formatPath != nil {
		path = u.g.formatPath(path, rt)
	}
	return strings.Trim(root+path, "/")
}

// IsValidURL reports whether path is already a full URL (or a fragment,
// protocol-relative, mailto:, tel: or sms: link) that To returns as is.
func IsValidURL(path string) bool {
	for _, p := range []string{"#", "//", "http://", "https://", "mailto:", "tel:", "sms:"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	pu, err := url.Parse(path)
	return err == nil && pu.Scheme != "" && pu.Host != "" && !strings.ContainsAny(path, " \t\n")
}

// To returns the absolute URL for a path. Extra values are appended as path
// segments. A path that is already a full URL is returned as is.
func (u URL) To(path string, extra ...string) string { return u.to(path, extra, nil) }

// Secure returns the HTTPS URL for a path, like To.
func (u URL) Secure(path string, extra ...string) string {
	t := true
	return u.to(path, extra, &t)
}

func (u URL) to(path string, extra []string, secure *bool) string {
	if IsValidURL(path) {
		return path
	}
	tail := make([]string, len(extra))
	for i, e := range extra {
		tail[i] = rawURLEncode(e)
	}
	root := formatRoot(u.scheme(secure), u.root())
	query := ""
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path, query = path[:i], path[i:]
	}
	return u.format(root, "/"+strings.Trim(path+"/"+strings.Join(tail, "/"), "/"), nil) + query
}

// Query returns the URL for a path with query values merged into its
// existing query string. A nil value removes the key.
func (u URL) Query(path string, query map[string]any, extra ...string) string {
	existing := ""
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path, existing = path[:i], path[i+1:]
	}
	merged := omap.New[string, any](0)
	if vals, err := url.ParseQuery(existing); err == nil {
		for _, kv := range strings.Split(existing, "&") {
			k, _, _ := strings.Cut(kv, "=")
			if k, err := url.QueryUnescape(k); err == nil && !merged.Has(k) {
				if v, ok := vals[k]; ok && len(v) > 0 {
					merged.Set(k, v[len(v)-1])
				}
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(query)) {
		if query[k] == nil {
			merged.Delete(k)
			continue
		}
		merged.Set(k, normalizeQueryValue(query[k]))
	}
	return strings.TrimRight(u.to(path+"?"+arr.Query(merged), extra, nil), "?")
}

func normalizeQueryValue(v any) any {
	switch x := v.(type) {
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(x))
		for k, s := range x {
			out[k] = s
		}
		return out
	case []any, map[string]any, *omap.Map[string, any], string, Encoded, nil:
		return x
	}
	return paramString(v)
}

// Asset returns the URL for a public asset, using the asset root when one
// was configured.
func (u URL) Asset(path string) string { return u.asset(path, nil) }

// SecureAsset returns the HTTPS URL for a public asset.
func (u URL) SecureAsset(path string) string {
	t := true
	return u.asset(path, &t)
}

func (u URL) asset(path string, secure *bool) string {
	if IsValidURL(path) {
		return path
	}
	root := u.g.assetRoot
	if root == "" {
		root = formatRoot(u.scheme(secure), u.root())
	}
	return strings.TrimSuffix(root, "/") + "/" + strings.Trim(path, "/")
}

// Current returns the URL of the current request without the query string.
func (u URL) Current() string {
	if u.c == nil {
		return u.To("/")
	}
	return u.To(u.c.R.URL.EscapedPath())
}

// Full returns the URL of the current request with its query string.
func (u URL) Full() string {
	if u.c == nil {
		return u.To("/")
	}
	return u.c.FullURL()
}

// Previous returns the URL of the previous request: the Referer header, or
// the URL recorded in the session, or the fallback, or the root.
func (u URL) Previous(fallback ...string) string {
	if u.c != nil {
		if ref := u.c.R.Header.Get("Referer"); ref != "" {
			return u.To(ref)
		}
		if s := u.c.Session(); s != nil {
			if p := s.PreviousURL(); p != "" {
				return p
			}
		}
	}
	if len(fallback) > 0 && fallback[0] != "" {
		return u.To(fallback[0])
	}
	return u.To("/")
}

// PreviousPath returns the path of the previous URL, without the query
// string or a trailing slash.
func (u URL) PreviousPath(fallback ...string) string {
	pu, err := url.Parse(u.Previous(fallback...))
	if err != nil || pu.EscapedPath() == "" {
		return "/"
	}
	p := strings.TrimRight(pu.EscapedPath(), "/")
	if p == "" {
		return "/"
	}
	return p
}

// Route returns the absolute URL of a named route. See KV for how
// parameters are passed.
func (u URL) Route(name string, params ...any) (string, error) {
	return u.route(name, params, true)
}

// RoutePath returns the URL of a named route without scheme and host.
func (u URL) RoutePath(name string, params ...any) (string, error) {
	return u.route(name, params, false)
}

// MustRoute is Route for templates and tests: it panics on error.
func (u URL) MustRoute(name string, params ...any) string {
	s, err := u.Route(name, params...)
	if err != nil {
		panic(err)
	}
	return s
}

func (u URL) route(name string, params []any, absolute bool) (string, error) {
	if u.g.router != nil {
		if rt, ok := u.g.router.ByName(name); ok {
			named, positional := collectParams(params)
			return u.toRoute(rt, named, positional, absolute)
		}
	}
	if u.g.missing != nil {
		if s, ok := u.g.missing(name, params, absolute); ok {
			return s, nil
		}
	}
	return "", &RouteNotFoundError{Name: name}
}

// ToRoute returns the URL of a route value.
func (u URL) ToRoute(rt *Route, absolute bool, params ...any) (string, error) {
	named, positional := collectParams(params)
	return u.toRoute(rt, named, positional, absolute)
}

// param is one URL parameter: a named one (key set) or a positional one.
type param struct {
	key string
	pos bool
	val any
}

func collectParams(args []any) (named []param, positional []any) {
	add := func(k string, v any) {
		for i := range named {
			if named[i].key == k {
				named[i].val = v
				return
			}
		}
		named = append(named, param{key: k, val: v})
	}
	for _, a := range args {
		switch x := a.(type) {
		case KV:
			add(x.Key, x.Value)
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				add(k, x[k])
			}
		case map[string]string:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				add(k, x[k])
			}
		case *omap.Map[string, any]:
			for k, v := range x.All() {
				add(k, v)
			}
		case []any:
			positional = append(positional, x...)
		case []string:
			for _, s := range x {
				positional = append(positional, s)
			}
		default:
			positional = append(positional, a)
		}
	}
	return named, positional
}

// templateNames lists the parameter names of a domain and URI template and
// which are optional, in the source's parameterNames order.
func templateNames(domain, uri string) (names []string, optional map[string]bool) {
	scan := func(s string) {
		for {
			open := strings.IndexByte(s, '{')
			if open < 0 {
				return
			}
			closing := strings.IndexByte(s[open:], '}')
			if closing < 0 {
				return
			}
			n := s[open+1 : open+closing]
			if strings.HasSuffix(n, "?") {
				n = strings.TrimSuffix(n, "?")
				if optional == nil {
					optional = map[string]bool{}
				}
				optional[n] = true
			}
			names = append(names, n)
			s = s[open+closing+1:]
		}
	}
	scan(domain)
	scan(uri)
	return names, optional
}

func (rt *Route) urlParams() ([]string, map[string]bool) {
	if rt.urlReady {
		return rt.urlNames, rt.urlOptional
	}
	return templateNames(rt.domain, rt.uri)
}

func isEmptyParam(v any) bool {
	s, ok := v.(string)
	return ok && s == ""
}

// formatParameters matches named and positional parameters to the route's
// parameters, following the source's RouteUrlGenerator::formatParameters.
func (u URL) formatParameters(rt *Route, named []param, positional []any) []param {
	names, optional := rt.urlParams()
	out := make([]param, 0, len(names)+len(named)+len(positional))
	var required []string
	for _, name := range names {
		if i := slices.IndexFunc(named, func(p param) bool { return p.key == name }); i >= 0 && named[i].val != nil {
			out = append(out, param{key: name, val: named[i].val})
			named = slices.Delete(slices.Clone(named), i, i+1)
			continue
		}
		if _, ok := u.defaultFor(defaultKey(rt, name)); !ok && !optional[name] {
			required = append(required, name)
		}
		out = append(out, param{key: name, val: ""})
	}
	positional = slices.Clone(positional)
	set := func(name string, v any) {
		for i := range out {
			if out[i].key == name {
				out[i].val = v
				return
			}
		}
	}

	if len(positional) == len(required) {
		for i := len(required) - 1; i >= 0 && len(positional) > 0; i-- {
			set(required[i], positional[len(positional)-1])
			positional = positional[:len(positional)-1]
		}
	}

	empty := 0
	for _, p := range out {
		if isEmptyParam(p.val) {
			empty++
		}
	}
	offset := 0
	switch {
	case len(required) > 0 && len(positional) != empty:
		offset = slices.IndexFunc(out, func(p param) bool { return p.key == required[0] })
		if remaining := empty - offset - len(positional); remaining < 0 {
			offset += remaining
		}
		offset = max(offset, 0)
	case len(required) == 0 && len(positional) != 0:
		remaining := len(positional)
		for i := len(out) - 1; i >= 0; i-- {
			if isEmptyParam(out[i].val) {
				offset = i
				remaining--
				if remaining == 0 {
					break
				}
			}
		}
	}
	for i := offset; i < len(out); i++ {
		if !isEmptyParam(out[i].val) {
			continue
		}
		if len(positional) > 0 {
			out[i].val = positional[0]
			positional = positional[1:]
		}
	}
	for i := range out {
		if isEmptyParam(out[i].val) {
			if d, ok := u.defaultFor(defaultKey(rt, out[i].key)); ok {
				out[i].val = d
			}
		}
	}

	out = append(out, named...)
	for _, v := range positional {
		out = append(out, param{pos: true, val: v})
	}
	for i := range out {
		v := out[i].val
		if field := rt.bindingFields[out[i].key]; field != "" && !out[i].pos {
			if f, ok := v.(RouteFielder); ok {
				v = f.RouteField(field)
			}
		}
		out[i].val = normalizeQueryValue(v)
	}
	return out
}

func defaultKey(rt *Route, name string) string {
	if field := rt.bindingFields[name]; field != "" {
		return name + ":" + field
	}
	return name
}

// paramString turns a parameter value into its URL text.
func paramString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case Encoded:
		return string(x)
	case RouteKeyer:
		return x.RouteKey()
	case fmt.Stringer:
		return x.String()
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// encodeParameter is the source's encodeParameter: %, ? and # in a value
// must not be read as URL syntax.
func encodeParameter(v any) string {
	if e, ok := v.(Encoded); ok {
		return string(e)
	}
	s := paramString(v)
	if !strings.ContainsAny(s, "%?#") {
		return s
	}
	return strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(s)
}

func pullKey(params *[]param, key string) (any, bool) {
	for i, p := range *params {
		if !p.pos && p.key == key {
			*params = slices.Delete(*params, i, i+1)
			return p.val, true
		}
	}
	return nil, false
}

func findKey(params []param, key string) (any, bool) {
	for _, p := range params {
		if !p.pos && p.key == key {
			return p.val, true
		}
	}
	return nil, false
}

func pullPositional(params *[]param) (any, bool) {
	for i, p := range *params {
		if p.pos {
			*params = slices.Delete(*params, i, i+1)
			return p.val, true
		}
	}
	return nil, false
}

// eachBrace calls fn for every "{...}" in s and replaces it with the result.
func eachBrace(s string, fn func(match string) string) string {
	if !strings.ContainsRune(s, '{') {
		return s
	}
	var b strings.Builder
	for {
		open := strings.IndexByte(s, '{')
		if open < 0 {
			break
		}
		closing := strings.IndexByte(s[open:], '}')
		if closing < 0 {
			break
		}
		b.WriteString(s[:open])
		b.WriteString(fn(s[open : open+closing+1]))
		s = s[open+closing+1:]
	}
	b.WriteString(s)
	return b.String()
}

func (u URL) replaceRouteParameters(path string, params *[]param) string {
	path = eachBrace(path, func(m string) string {
		name := strings.TrimSuffix(m[1:len(m)-1], "?")
		if v, ok := findKey(*params, name); ok && v != nil && !isEmptyParam(v) {
			pullKey(params, name)
			return encodeParameter(v)
		}
		if d, ok := u.defaultFor(name); ok {
			return encodeParameter(d)
		}
		if v, ok := findKey(*params, name); ok && v != nil {
			pullKey(params, name)
		}
		return m
	})
	path = eachBrace(path, func(m string) string {
		hasPos := slices.ContainsFunc(*params, func(p param) bool { return p.pos })
		if !hasPos && !strings.HasSuffix(m, "?}") {
			return m
		}
		v, _ := pullPositional(params)
		return encodeParameter(v)
	})
	path = eachBrace(path, func(m string) string {
		if strings.HasSuffix(m, "?}") {
			return ""
		}
		return m
	})
	return strings.Trim(path, "/")
}

func (u URL) toRoute(rt *Route, named []param, positional []any, absolute bool) (string, error) {
	params := u.formatParameters(rt, named, positional)

	scheme := u.scheme(nil)
	root := formatRoot(scheme, u.root())
	if rt.domain != "" {
		domain := strings.TrimPrefix(strings.TrimPrefix(rt.domain, "http://"), "https://")
		root = u.addPort(scheme + domain)
	}
	root = u.replaceRouteParameters(root, &params)
	uri := u.format(root, u.replaceRouteParameters(rt.uri, &params), rt)
	uri = addQueryString(uri, params)

	if missing := missingParams(uri); len(missing) > 0 {
		return "", missingParamsError(rt, missing)
	}
	uri = encodeURI(uri)
	if !absolute {
		uri = stripRoot(uri)
		return "/" + strings.TrimLeft(uri, "/"), nil
	}
	return uri, nil
}

// stripRoot removes "scheme://host" from the start of a URL, the source's
// preg_replace('#^(//|[^/?])+#', ”, $uri).
func stripRoot(uri string) string {
	i := 0
	for i < len(uri) {
		if strings.HasPrefix(uri[i:], "//") {
			i += 2
			continue
		}
		if uri[i] == '/' || uri[i] == '?' {
			break
		}
		i++
	}
	return uri[i:]
}

func (u URL) addPort(domain string) string {
	var secure bool
	var port int
	switch {
	case u.c != nil && u.g.forcedRoot == "":
		secure, port = u.c.IsSecure(), u.c.Port()
	default:
		pu, err := url.Parse(u.root())
		if err != nil {
			return domain
		}
		secure = pu.Scheme == "https"
		port = 80
		if secure {
			port = 443
		}
		if p, err := strconv.Atoi(pu.Port()); err == nil {
			port = p
		}
	}
	if secure && port == 443 || !secure && port == 80 {
		return domain
	}
	return domain + ":" + strconv.Itoa(port)
}

func addQueryString(uri string, params []param) string {
	fragment, hasFragment := "", false
	if i := strings.IndexByte(uri, '#'); i >= 0 {
		uri, fragment, hasFragment = uri[:i], uri[i+1:], true
	}
	uri += routeQueryString(params)
	if hasFragment {
		uri += "#" + fragment
	}
	return uri
}

func routeQueryString(params []param) string {
	if len(params) == 0 {
		return ""
	}
	keyed := omap.New[string, any](len(params))
	var numeric []string
	for _, p := range params {
		e, isEncoded := p.val.(Encoded)
		switch {
		case p.pos && isEncoded:
			numeric = append(numeric, string(e))
		case p.pos:
			numeric = append(numeric, rawURLEncode(paramString(p.val)))
		case isEncoded:
			keyed.Set(p.key, string(e))
		default:
			keyed.Set(p.key, p.val)
		}
	}
	q := arr.Query(keyed)
	if len(numeric) > 0 {
		q += "&" + strings.Join(numeric, "&")
	}
	q = strings.Trim(q, "&")
	if q == "" {
		return ""
	}
	return "?" + q
}

func missingParams(uri string) []string {
	var out []string
	eachBrace(uri, func(m string) string {
		out = append(out, m[1:len(m)-1])
		return m
	})
	return out
}

func missingParamsError(rt *Route, missing []string) error {
	label := "parameter"
	if len(missing) != 1 {
		label = "parameters"
	}
	msg := fmt.Sprintf("Missing required %s for [Route: %s] [URI: %s]", label, rt.name, rt.uri)
	if len(missing) > 0 {
		msg += fmt.Sprintf(" [Missing %s: %s]", label, strings.Join(missing, ", "))
	}
	return &URLGenerationError{Message: msg + "."}
}

// rawURLEncode is PHP's rawurlencode: everything but A-Z a-z 0-9 - _ . ~
// is percent-encoded.
func rawURLEncode(s string) string { return percentEncode(s, false) }

// encodeURI is strtr(rawurlencode($uri), $dontEncode): it encodes like
// rawurlencode but keeps URL syntax characters and existing escapes.
func encodeURI(s string) string { return percentEncode(s, true) }

func percentEncode(s string, keepSyntax bool) string {
	const hexdig = "0123456789ABCDEF"
	n := 0
	for i := 0; i < len(s); i++ {
		if !keepByte(s[i], keepSyntax) {
			n++
		}
	}
	if n == 0 {
		return s
	}
	b := make([]byte, 0, len(s)+2*n)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if keepByte(c, keepSyntax) {
			b = append(b, c)
			continue
		}
		b = append(b, '%', hexdig[c>>4], hexdig[c&15])
	}
	return string(b)
}

func keepByte(c byte, keepSyntax bool) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', c == '-', c == '_', c == '.', c == '~':
		return true
	}
	if keepSyntax {
		return strings.IndexByte("/@:;,=+!*|?&#%", c) >= 0
	}
	return false
}

// ----- signed URLs -----

// SignedRoute returns an absolute URL to a named route with a signature
// query parameter, which HasValidSignature verifies.
func (u URL) SignedRoute(name string, params ...any) (string, error) {
	return u.signed(name, nil, true, params)
}

// SignedRoutePath is SignedRoute without scheme and host. Verify it with
// HasValidSignature(c, false).
func (u URL) SignedRoutePath(name string, params ...any) (string, error) {
	return u.signed(name, nil, false, params)
}

// TemporarySignedRoute returns a signed URL that expires at the given time.
func (u URL) TemporarySignedRoute(name string, expires time.Time, params ...any) (string, error) {
	return u.signed(name, &expires, true, params)
}

// TemporarySignedRoutePath is TemporarySignedRoute without scheme and host.
func (u URL) TemporarySignedRoutePath(name string, expires time.Time, params ...any) (string, error) {
	return u.signed(name, &expires, false, params)
}

func (u URL) signed(name string, expires *time.Time, absolute bool, params []any) (string, error) {
	named, positional := collectParams(params)
	for _, p := range named {
		switch p.key {
		case "signature":
			return "", &URLGenerationError{Message: `"Signature" is a reserved parameter when generating signed routes. Please rename your route parameter.`}
		case "expires":
			return "", &URLGenerationError{Message: `"Expires" is a reserved parameter when generating signed routes. Please rename your route parameter.`}
		}
	}
	if expires != nil {
		named = append(named, param{key: "expires", val: strconv.FormatInt(expires.Unix(), 10)})
	}
	slices.SortStableFunc(named, func(a, b param) int { return strings.Compare(a.key, b.key) })
	keys := u.g.signingKeys()
	if len(keys) == 0 {
		return "", &URLGenerationError{Message: "No signing key is configured for signed URLs."}
	}

	rt, ok := u.lookup(name)
	if !ok {
		return "", &RouteNotFoundError{Name: name}
	}
	base, err := u.toRoute(rt, named, positional, absolute)
	if err != nil {
		return "", err
	}
	named = append(named, param{key: "signature", val: sign(base, keys[0])})
	return u.toRoute(rt, named, positional, absolute)
}

func (u URL) lookup(name string) (*Route, bool) {
	if u.g.router == nil {
		return nil, false
	}
	return u.g.router.ByName(name)
}

func (g *URLGenerator) signingKeys() []string {
	if g.keys == nil {
		return nil
	}
	return g.keys()
}

func sign(s, key string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

// SignatureOption configures VerifySignature.
type SignatureOption func(*signatureCheck)

type signatureCheck struct {
	relative bool
	ignore   func(param string) bool
}

// Relative checks a signature that covers only the path and query, as
// made by a relative SignedRoute. By default the scheme and host are
// covered too.
func Relative() SignatureOption { return func(s *signatureCheck) { s.relative = true } }

// Ignore leaves the named query parameters, such as tracking parameters
// added after signing, out of the check. It adds to earlier Ignore and
// IgnoreFunc options.
func Ignore(params ...string) SignatureOption {
	params = slices.Clone(params)
	return IgnoreFunc(func(p string) bool { return slices.Contains(params, p) })
}

// IgnoreFunc leaves the query parameters for which ignore returns true
// out of the check. It adds to earlier Ignore and IgnoreFunc options.
func IgnoreFunc(ignore func(param string) bool) SignatureOption {
	return func(s *signatureCheck) {
		if prev := s.ignore; prev != nil {
			s.ignore = func(p string) bool { return prev(p) || ignore(p) }
			return
		}
		s.ignore = ignore
	}
}

// VerifySignature checks the request's URL signature. It returns nil for a
// correct signature that has not expired, ErrInvalidSignature for a
// missing or wrong one, and ErrSignatureExpired for a correct one whose
// expires time has passed. Both errors render as 403.
func (g *URLGenerator) VerifySignature(c *http.Ctx, opts ...SignatureOption) error {
	var s signatureCheck
	for _, o := range opts {
		o(&s)
	}
	if !g.correctSignature(c, !s.relative, s.ignore) {
		return ErrInvalidSignature
	}
	if !g.signatureNotExpired(c) {
		return ErrSignatureExpired
	}
	return nil
}

// HasValidSignature reports whether the request has a correct signature
// that has not expired.
//
// Deprecated: use VerifySignature. HasValidSignature will be removed in 1.0.
func (g *URLGenerator) HasValidSignature(c *http.Ctx, absolute bool, ignore ...string) bool {
	return g.VerifySignature(c, legacySignatureOptions(absolute, Ignore(ignore...))...) == nil
}

// HasValidSignatureFunc is HasValidSignature with a function that selects
// the query parameters to ignore.
//
// Deprecated: use VerifySignature with IgnoreFunc. HasValidSignatureFunc
// will be removed in 1.0.
func (g *URLGenerator) HasValidSignatureFunc(c *http.Ctx, absolute bool, ignore func(param string) bool) bool {
	return g.VerifySignature(c, legacySignatureOptions(absolute, IgnoreFunc(ignore))...) == nil
}

// HasCorrectSignature reports whether the request's signature matches its
// URL under any of the signing keys, whether or not it has expired.
//
// Deprecated: use VerifySignature, which returns ErrSignatureExpired for
// a correct but expired signature. HasCorrectSignature will be removed in
// 1.0.
func (g *URLGenerator) HasCorrectSignature(c *http.Ctx, absolute bool, ignore ...string) bool {
	return g.correctSignature(c, absolute, func(p string) bool { return slices.Contains(ignore, p) })
}

// HasCorrectSignatureFunc is HasCorrectSignature with a function that
// selects the query parameters to ignore.
//
// Deprecated: use VerifySignature with IgnoreFunc.
// HasCorrectSignatureFunc will be removed in 1.0.
func (g *URLGenerator) HasCorrectSignatureFunc(c *http.Ctx, absolute bool, ignore func(param string) bool) bool {
	return g.correctSignature(c, absolute, ignore)
}

// SignatureHasNotExpired reports whether the request's expires parameter,
// if any, is still in the future.
//
// Deprecated: use VerifySignature, which returns ErrSignatureExpired.
// SignatureHasNotExpired will be removed in 1.0.
func (g *URLGenerator) SignatureHasNotExpired(c *http.Ctx) bool { return g.signatureNotExpired(c) }

func legacySignatureOptions(absolute bool, ignore SignatureOption) []SignatureOption {
	if absolute {
		return []SignatureOption{ignore}
	}
	return []SignatureOption{Relative(), ignore}
}

// correctSignature reports whether the request's signature matches its URL
// under any of the signing keys.
func (g *URLGenerator) correctSignature(c *http.Ctx, absolute bool, ignore func(param string) bool) bool {
	v, ok := c.LookupQuery("signature")
	signature, isString := v.(string)
	if !ok || !isString {
		return false
	}
	var target string
	if absolute {
		target = strings.TrimRight(c.Scheme()+"://"+c.HTTPHost()+c.R.URL.EscapedPath(), "/")
	} else {
		target = "/" + strings.Trim(c.R.URL.EscapedPath(), "/")
	}
	var kept []string
	for _, part := range strings.Split(c.R.URL.RawQuery, "&") {
		key, _, _ := strings.Cut(part, "=")
		if key == "signature" || ignore != nil && ignore(key) {
			continue
		}
		kept = append(kept, part)
	}
	original := strings.TrimRight(target+"?"+strings.Join(kept, "&"), "?")
	for _, key := range g.signingKeys() {
		if hmac.Equal([]byte(sign(original, key)), []byte(signature)) {
			return true
		}
	}
	return false
}

// signatureNotExpired reports whether the request's expires parameter, if
// any, is still in the future.
func (g *URLGenerator) signatureNotExpired(c *http.Ctx) bool {
	v, ok := c.LookupQuery("expires")
	if !ok || v == nil {
		return true
	}
	s, isString := v.(string)
	if !isString {
		return false
	}
	if s == "" || s == "0" {
		return true
	}
	ts, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return false
	}
	return chrono.Now(c).Unix() <= ts
}

// ----- router integration -----

// URL returns the router's URL generator, creating a default one on first
// use. Replace it with SetURLGenerator to configure keys or a root URL.
func (r *Router) URL() *URLGenerator {
	if g := r.urlGen.Load(); g != nil {
		return g
	}
	r.urlGen.CompareAndSwap(nil, NewURLGenerator(r))
	return r.urlGen.Load()
}

// SetURLGenerator sets the generator returned by URL.
func (r *Router) SetURLGenerator(g *URLGenerator) { r.urlGen.Store(g) }

var plainGenerator = NewURLGenerator(nil)

// URLFor returns the URL generator of the router that matched c, bound to
// c. Without a matched route it returns a generator with no named routes.
// It is how handlers build URLs:
//
//	u := routing.URLFor(c)
//	link, err := u.Route("posts.show", post.ID)
//
// URLGenerator.For and Router.URL are for code that holds the router, such
// as providers and tests.
func URLFor(c *http.Ctx) URL {
	if rt := CurrentRoute(c); rt != nil && rt.router != nil {
		return rt.router.URL().For(c)
	}
	return plainGenerator.For(c)
}

// VerifySignature checks the request's URL signature; see
// URLGenerator.VerifySignature.
func (u URL) VerifySignature(opts ...SignatureOption) error { return u.g.VerifySignature(u.c, opts...) }

// chronoNow is the generation-time clock, for TemporarySignedRoute callers
// that pass durations.
func (u URL) chronoNow() time.Time { return chrono.Now(u.ctx()) }

// TemporarySignedRouteFor is TemporarySignedRoute with an expiry relative to
// now, read from the request's clock.
func (u URL) TemporarySignedRouteFor(name string, ttl time.Duration, params ...any) (string, error) {
	return u.TemporarySignedRoute(name, u.chronoNow().Add(ttl), params...)
}
