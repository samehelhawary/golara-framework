package foundation

import (
	"fmt"
	"slices"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/session"
)

// ErrMissingAppKey is returned by the middleware that need encryption
// (cookies, sessions, CSRF) when app.key is empty, the source framework's
// MissingAppKeyException. Run "key:generate" to create a key.
var ErrMissingAppKey = errors.New("No application encryption key has been specified.") //nolint:revive // the source framework's message, kept verbatim

// DefaultMaxPostSize is the request body limit of the global
// ValidatePostSize middleware: 8 MiB, PHP's default post_max_size.
const DefaultMaxPostSize = 8 << 20

// Middleware configures the HTTP middleware stack. It is the equivalent of
// the source framework's withMiddleware configurator; get one with
// Builder.WithMiddleware.
//
// The default global stack, in order, is ValidatePathEncoding,
// TrustHosts (when enabled), TrustProxies (when proxies are set),
// HandleCORS, PreventRequestsDuringMaintenance, ValidatePostSize,
// TrimStrings and ConvertEmptyStringsToNull. The "web" group is
// EncryptCookies, StartSession, ShareErrorsFromSession,
// PreventRequestForgery and SubstituteBindings; the "api" group is
// SubstituteBindings.
type Middleware struct {
	prepend, append  []any
	groupPrepend     map[string][]any
	groupAppend      map[string][]any
	aliases          map[string]routing.MiddlewareFactory
	priority         []string
	trustProxies     []string
	trustHosts       []string
	trustHostsOn     bool
	trustSubdomains  bool
	encryptExcept    []string
	csrf             middleware.CSRFConfig
	trimExcept       []string
	maxPostSize      int64
	cors             *middleware.CORSOptions
	maintenanceExcpt []string
	throttleAPI      string
	throttleRedis    bool
	authRedirects    authRedirects
}

func newMiddleware() *Middleware {
	return &Middleware{
		groupPrepend: map[string][]any{},
		groupAppend:  map[string][]any{},
		aliases:      map[string]routing.MiddlewareFactory{},
		maxPostSize:  DefaultMaxPostSize,
	}
}

// Prepend adds global middleware before the defaults.
func (m *Middleware) Prepend(entries ...any) *Middleware {
	m.prepend = append(m.prepend, entries...)
	return m
}

// Append adds global middleware after the defaults.
func (m *Middleware) Append(entries ...any) *Middleware {
	m.append = append(m.append, entries...)
	return m
}

// WebAppend adds entries to the "web" group, after its defaults.
func (m *Middleware) WebAppend(entries ...any) *Middleware { return m.group("web", entries, nil) }

// WebPrepend adds entries to the "web" group, before its defaults.
func (m *Middleware) WebPrepend(entries ...any) *Middleware { return m.group("web", nil, entries) }

// APIAppend adds entries to the "api" group, after its defaults.
func (m *Middleware) APIAppend(entries ...any) *Middleware { return m.group("api", entries, nil) }

// APIPrepend adds entries to the "api" group, before its defaults.
func (m *Middleware) APIPrepend(entries ...any) *Middleware { return m.group("api", nil, entries) }

// Web adds entries to the "web" group: append after the defaults, prepend
// before them.
//
// Deprecated: use WebAppend and WebPrepend. Web will be removed in 1.0.
func (m *Middleware) Web(appendEntries []any, prependEntries ...any) *Middleware {
	return m.group("web", appendEntries, prependEntries)
}

// API adds entries to the "api" group, as Web does for "web".
//
// Deprecated: use APIAppend and APIPrepend. API will be removed in 1.0.
func (m *Middleware) API(appendEntries []any, prependEntries ...any) *Middleware {
	return m.group("api", appendEntries, prependEntries)
}

func (m *Middleware) group(name string, app, pre []any) *Middleware {
	m.groupAppend[name] = append(m.groupAppend[name], app...)
	m.groupPrepend[name] = append(m.groupPrepend[name], pre...)
	return m
}

// Alias registers a middleware alias, replacing a default one of the same
// name.
func (m *Middleware) Alias(name string, f routing.MiddlewareFactory) *Middleware {
	m.aliases[name] = f
	return m
}

// Priority replaces the middleware priority list.
func (m *Middleware) Priority(names ...string) *Middleware {
	m.priority = slices.Clone(names)
	return m
}

// TrustProxies trusts the given proxies ("*" for all, CIDRs, addresses or
// REMOTE_ADDR), so the client IP, scheme and host honour X-Forwarded-*.
func (m *Middleware) TrustProxies(at ...string) *Middleware {
	m.trustProxies = append(m.trustProxies, at...)
	return m
}

// TrustHosts enables the host allowlist. With no patterns, the host of
// app.url (and, when subdomains is true, its subdomains) is trusted.
func (m *Middleware) TrustHosts(subdomains bool, patterns ...string) *Middleware {
	m.trustHostsOn = true
	m.trustSubdomains = subdomains
	m.trustHosts = append(m.trustHosts, patterns...)
	return m
}

// EncryptCookies leaves the named cookies unencrypted.
func (m *Middleware) EncryptCookies(except ...string) *Middleware {
	m.encryptExcept = append(m.encryptExcept, except...)
	return m
}

// ValidateCSRFTokens excludes path patterns from CSRF verification.
func (m *Middleware) ValidateCSRFTokens(except ...string) *Middleware {
	m.csrf.Except = append(m.csrf.Except, except...)
	return m
}

// PreventRequestForgery adjusts the CSRF options (origin-only mode,
// same-site requests, the XSRF-TOKEN cookie). The session options are
// filled in from the session configuration.
func (m *Middleware) PreventRequestForgery(fn func(cfg *middleware.CSRFConfig)) *Middleware {
	fn(&m.csrf)
	return m
}

// TrimStrings leaves the named input keys untrimmed; keys may use "*"
// wildcards.
func (m *Middleware) TrimStrings(except ...string) *Middleware {
	m.trimExcept = append(m.trimExcept, except...)
	return m
}

// MaxPostSize sets the ValidatePostSize limit in bytes; 0 removes it.
func (m *Middleware) MaxPostSize(n int64) *Middleware {
	m.maxPostSize = n
	return m
}

// CORS replaces the CORS options. Without it the options come from the
// "cors" config section, falling back to middleware.DefaultCORSOptions.
func (m *Middleware) CORS(o middleware.CORSOptions) *Middleware {
	m.cors = &o
	return m
}

// PreventRequestsDuringMaintenance keeps the given path patterns reachable
// while the application is down.
func (m *Middleware) PreventRequestsDuringMaintenance(except ...string) *Middleware {
	m.maintenanceExcpt = append(m.maintenanceExcpt, except...)
	return m
}

// ThrottleAPI adds the named rate limiter ("api" when empty) to the "api"
// group, the source framework's throttleApi.
func (m *Middleware) ThrottleAPI(limiter ...string) *Middleware {
	m.throttleAPI = "api"
	if len(limiter) > 0 && limiter[0] != "" {
		m.throttleAPI = limiter[0]
	}
	return m
}

// ThrottleWithRedis makes the "throttle" middleware count in Redis with
// the DurationLimiter scripts on the default connection, the source
// framework's throttleWithRedis.
func (m *Middleware) ThrottleWithRedis() *Middleware {
	m.throttleRedis = true
	return m
}

// WithMiddleware configures the HTTP middleware stack; see Middleware.
func (b *Builder) WithMiddleware(fns ...func(m *Middleware)) *Builder {
	b.middleware = append(b.middleware, fns...)
	return b
}

// Encrypter returns the application encrypter, built from app.key,
// app.cipher and app.previous_keys. It returns ErrMissingAppKey when no key
// is set.
func (a *App) Encrypter() (*crypt.Encrypter, error) {
	if a.encrypter == nil {
		return nil, a.encrypterErr
	}
	return a.encrypter, nil
}

// Sessions returns the session manager.
func (a *App) Sessions() *session.Manager { return a.sessions }

// RateLimiter returns the rate limiter. Register named limiters on it in a
// provider's Boot method:
//
//	a.RateLimiter().For("api", func(c *http.Ctx) []ratelimit.Limit { ... })
func (a *App) RateLimiter() *ratelimit.Limiter { return a.limiter }

// URL returns the URL generator.
func (a *App) URL() *routing.URLGenerator { return a.router.URL() }

// registerHTTPServices builds the encrypter, session manager, rate limiter
// and URL generator, and binds them in the container, so providers can use
// them while they boot.
func (a *App) registerHTTPServices() error {
	c := a.container
	a.debug = config.Get[bool](a.config, "app.debug")
	key := config.Get[string](a.config, "app.key")
	a.encrypter, a.encrypterErr = buildEncrypter(a.config, key)
	if a.encrypter != nil {
		container.Instance(c, a.encrypter)
	}
	// An unusable key does not fail boot, so key:generate can still run; the
	// error surfaces from Encrypter and the middleware that need it.

	a.sessions = session.NewManager(session.ConfigFromRepository(a.config), a.encrypter)
	container.Instance(c, a.sessions)

	a.limiter = ratelimit.New(ratelimit.Lazy(a.rateLimitStore))
	container.Instance(c, a.limiter)

	opts := []routing.URLOption{
		routing.WithKeyResolver(func() []string { return signingKeys(a.config) }),
	}
	if root := config.Get[string](a.config, "app.url"); root != "" {
		// As in the source framework the request's own root is used; app.url
		// only applies outside requests (console, queued jobs).
		opts = append(opts, routing.WithDefaultRoot(root))
	}
	if asset := config.Get[string](a.config, "app.asset_url"); asset != "" {
		opts = append(opts, routing.WithAssetURL(asset))
	}
	a.router.SetURLGenerator(routing.NewURLGenerator(a.router, opts...))
	container.Instance(c, a.router.URL())
	return nil
}

func buildEncrypter(cfg *config.Repository, key string) (*crypt.Encrypter, error) {
	if key == "" {
		return nil, ErrMissingAppKey
	}
	k, err := crypt.ParseKey(key)
	if err != nil {
		return nil, fmt.Errorf("foundation: app.key: %w", err)
	}
	var prev [][]byte
	for _, p := range config.Get[[]string](cfg, "app.previous_keys") {
		if p == "" {
			continue
		}
		pk, err := crypt.ParseKey(p)
		if err != nil {
			return nil, fmt.Errorf("foundation: app.previous_keys: %w", err)
		}
		prev = append(prev, pk)
	}
	cipher := config.Get(cfg, "app.cipher", "AES-256-CBC")
	return crypt.New(k, cipher, crypt.WithPreviousKeys(prev...))
}

// signingKeys returns the URL-signing keys: app.key, then
// app.previous_keys, used as raw strings as the source framework does.
func signingKeys(cfg *config.Repository) []string {
	keys := []string{config.Get[string](cfg, "app.key")}
	for _, p := range config.Get[[]string](cfg, "app.previous_keys") {
		if p != "" {
			keys = append(keys, p)
		}
	}
	return keys
}

// installMiddleware registers the default aliases, groups and global
// middleware, then applies the WithMiddleware configuration.
func (b *Builder) installMiddleware(a *App) error {
	m := newMiddleware()
	for _, fn := range b.middleware {
		fn(m)
	}
	r := a.router

	sessCfg := a.sessions.Config()
	needKey := func(mw func(enc *crypt.Encrypter) http.Middleware) http.Middleware {
		if a.encrypter == nil {
			err := a.encrypterErr
			return func(http.Handler) http.Handler {
				return func(*http.Ctx) error { return err }
			}
		}
		return mw(a.encrypter)
	}

	csrf := m.csrf
	csrf.Session = sessCfg
	if csrf.Skip == nil && a.RunningUnitTests() {
		// The source framework skips CSRF checks while running unit tests.
		csrf.Skip = func(*http.Ctx) bool { return true }
	}

	aliases := map[string]routing.MiddlewareFactory{
		"cache.headers":                 middleware.CacheHeadersFactory(),
		routing.MiddlewarePrecognitive:  routing.Simple(middleware.HandlePrecognitiveRequests()),
		"signed":                        middleware.ValidateSignatureFactory(r.URL()),
		routing.MiddlewareThrottle:      a.throttle(m.throttleRedis).Factory,
		routing.MiddlewareBindings:      routing.Simple(routing.SubstituteBindings(r)),
		routing.MiddlewareCan:           gate.CanFactory(a.gate),
		routing.MiddlewareQueuedCookies: routing.Simple(func(next http.Handler) http.Handler { return next }),
		routing.MiddlewareShareErrors:   routing.Simple(middleware.ShareErrorsFromSession()),
		routing.MiddlewareEncryptCookie: routing.Simple(needKey(func(enc *crypt.Encrypter) http.Middleware {
			return middleware.EncryptCookies(enc, middleware.EncryptCookiesOptions{Except: m.encryptExcept})
		})),
		routing.MiddlewareStartSession: routing.Simple(middleware.StartSession(a.sessions,
			middleware.OnSessionSaveError(func(c *http.Ctx, err error) { a.handler.Report(c, err) }))),
		routing.MiddlewareCSRF: routing.Simple(needKey(func(enc *crypt.Encrypter) http.Middleware {
			return middleware.PreventRequestForgery(enc, csrf)
		})),
	}
	a.addAuthAliases(aliases, m)
	for name, f := range m.aliases {
		aliases[name] = f
	}
	for name, f := range aliases {
		r.AliasMiddleware(name, f)
	}
	if m.priority != nil {
		r.SetPriority(m.priority)
	}

	groups := routing.DefaultGroups()
	if m.throttleAPI != "" {
		groups["api"] = append(groups["api"], routing.MiddlewareThrottle+":"+m.throttleAPI)
	}
	for name := range m.groupAppend {
		if _, ok := groups[name]; !ok {
			groups[name] = nil
		}
	}
	for name, entries := range groups {
		all := slices.Concat(m.groupPrepend[name], entries, m.groupAppend[name])
		r.MiddlewareGroup(name, all...)
	}

	global, err := b.globalMiddleware(a, m, sessCfg)
	if err != nil {
		return err
	}
	r.Use(slices.Concat(m.prepend, global, m.append)...)
	return nil
}

func (b *Builder) globalMiddleware(a *App, m *Middleware, sessCfg session.Config) ([]any, error) {
	global := []any{middleware.ValidatePathEncoding()}
	// As in the source framework, hosts are not checked in the local and
	// testing environments.
	if m.trustHostsOn && !a.IsLocal() && !a.RunningUnitTests() {
		patterns := m.trustHosts
		if len(patterns) == 0 {
			patterns = []string{middleware.HostPattern(config.Get[string](a.config, "app.url"), m.trustSubdomains)}
		}
		mw, err := middleware.TrustHosts(patterns...)
		if err != nil {
			return nil, err
		}
		global = append(global, mw)
	}
	if len(m.trustProxies) > 0 {
		mw, err := middleware.TrustProxies(m.trustProxies...)
		if err != nil {
			return nil, err
		}
		global = append(global, mw)
	}
	corsOpts := corsOptions(a.config)
	if m.cors != nil {
		corsOpts = *m.cors
	}
	cors, err := middleware.HandleCORS(corsOpts)
	if err != nil {
		return nil, err
	}
	global = append(global,
		cors,
		middleware.PreventRequestsDuringMaintenance(a.maintenance, middleware.MaintenanceOptions{
			Except:       m.maintenanceExcpt,
			CookiePath:   sessCfg.Path,
			CookieDomain: sessCfg.Domain,
			Secure:       sessCfg.Secure,
		}),
	)
	if m.maxPostSize > 0 {
		global = append(global, middleware.ValidatePostSize(m.maxPostSize))
	}
	global = append(global,
		middleware.TrimStrings(middleware.TrimOptions{Except: m.trimExcept}),
		middleware.ConvertEmptyStringsToNull(),
	)
	return global, nil
}

// corsOptions reads the "cors" config section (the source framework's
// config/cors.php keys) over middleware.DefaultCORSOptions.
func corsOptions(cfg *config.Repository) middleware.CORSOptions {
	o := middleware.DefaultCORSOptions()
	list := func(key string, dst *[]string) {
		if cfg.Has("cors." + key) {
			*dst = config.Get[[]string](cfg, "cors."+key)
		}
	}
	list("paths", &o.Paths)
	list("allowed_methods", &o.AllowedMethods)
	list("allowed_origins", &o.AllowedOrigins)
	list("allowed_origins_patterns", &o.AllowedOriginsPatterns)
	list("allowed_headers", &o.AllowedHeaders)
	list("exposed_headers", &o.ExposedHeaders)
	if cfg.Has("cors.max_age") {
		o.MaxAge = config.Get[int](cfg, "cors.max_age")
	}
	if cfg.Has("cors.supports_credentials") {
		o.SupportsCredentials = config.Get[bool](cfg, "cors.supports_credentials")
	}
	return o
}
