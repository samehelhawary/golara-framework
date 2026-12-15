package foundation

import (
	"context"
	stderrors "errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/samehelhawary/golara-framework/routing"

	"github.com/samehelhawary/golara-framework/log"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// PathOption customizes an application path. Pass it to Configure.
type PathOption func(*paths)

// UseBasePath sets the application root. Relative paths are made absolute.
// When it is not given, the working directory is used.
func UseBasePath(dir string) PathOption {
	return func(p *paths) {
		*p = withBase(*p, absolute(dir))
	}
}

// withBase moves every path that still has its default value under base.
func withBase(p paths, base string) paths {
	old := defaultPaths(p.base)
	nw := defaultPaths(base)
	set := func(cur *string, oldDefault, newDefault string) {
		if *cur == oldDefault {
			*cur = newDefault
		}
	}
	set(&p.bootstrap, old.bootstrap, nw.bootstrap)
	set(&p.config, old.config, nw.config)
	set(&p.database, old.database, nw.database)
	set(&p.lang, old.lang, nw.lang)
	set(&p.public, old.public, nw.public)
	set(&p.resources, old.resources, nw.resources)
	set(&p.storage, old.storage, nw.storage)
	set(&p.envDir, old.envDir, nw.envDir)
	p.base = base
	return p
}

func relTo(base, dir string) string {
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(base, dir)
}

// UseBootstrapPath sets the bootstrap directory, relative to the base path
// unless absolute.
func UseBootstrapPath(dir string) PathOption {
	return func(p *paths) { p.bootstrap = relTo(p.base, dir) }
}

// UseConfigPath sets the config directory.
func UseConfigPath(dir string) PathOption { return func(p *paths) { p.config = relTo(p.base, dir) } }

// UseDatabasePath sets the database directory.
func UseDatabasePath(dir string) PathOption {
	return func(p *paths) { p.database = relTo(p.base, dir) }
}

// UseLangPath sets the language files directory.
func UseLangPath(dir string) PathOption { return func(p *paths) { p.lang = relTo(p.base, dir) } }

// UsePublicPath sets the public web root.
func UsePublicPath(dir string) PathOption { return func(p *paths) { p.public = relTo(p.base, dir) } }

// UseResourcePath sets the resources directory.
func UseResourcePath(dir string) PathOption {
	return func(p *paths) { p.resources = relTo(p.base, dir) }
}

// UseStoragePath sets the storage directory.
func UseStoragePath(dir string) PathOption {
	return func(p *paths) { p.storage = relTo(p.base, dir) }
}

// UseEnvironmentPath sets the directory that holds the environment file.
func UseEnvironmentPath(dir string) PathOption {
	return func(p *paths) { p.envDir = relTo(p.base, dir) }
}

// UseEnvironmentFile sets the environment file name, ".env" by default.
func UseEnvironmentFile(name string) PathOption { return func(p *paths) { p.envFile = name } }

// LoggerFactory builds the application logger once configuration is loaded.
// The returned io.Closer, if not nil, is closed by App.Shutdown.
type LoggerFactory func(app *App) (*slog.Logger, io.Closer, error)

// Builder configures an application before it is created, the equivalent of
// the source framework's ApplicationBuilder. Its methods return the builder
// so calls can be chained. A Builder is not safe for concurrent use.
type Builder struct {
	paths        paths
	envName      string
	envLookup    func(string) (string, bool)
	console      bool
	providers    []Provider
	bindings     []func(c *container.Container)
	configs      []func(r *config.Repository) error
	exceptions   []func(h *errors.Handler)
	logger       LoggerFactory
	booting      []func(*App) error
	booted       []func(*App) error
	deferWorkers int
	shutdown     time.Duration
	clock        chrono.Clock
	commands     []console.Command
	routing      []func(r *routing.Router)
	middleware   []func(m *Middleware)
}

// Configure starts building an application. With no options, the base path
// is the working directory.
func Configure(opts ...PathOption) *Builder {
	b := &Builder{paths: defaultPaths(absolute(""))}
	for _, o := range opts {
		o(&b.paths)
	}
	return b
}

// WithProviders adds service providers, registered in the given order after
// the framework's base providers.
func (b *Builder) WithProviders(ps ...Provider) *Builder {
	b.providers = append(b.providers, ps...)
	return b
}

// WithBindings adds hooks that register bindings directly on the container.
// Hooks run after the base bindings and before the providers, the
// equivalent of the source framework's withBindings and withSingletons.
func (b *Builder) WithBindings(fns ...func(c *container.Container)) *Builder {
	b.bindings = append(b.bindings, fns...)
	return b
}

// WithConfig adds hooks that adjust configuration after the "app" section
// is loaded from the environment.
func (b *Builder) WithConfig(fns ...func(r *config.Repository) error) *Builder {
	b.configs = append(b.configs, fns...)
	return b
}

// WithExceptions adds hooks that configure the error handler, the
// equivalent of the source framework's withExceptions.
func (b *Builder) WithExceptions(fns ...func(h *errors.Handler)) *Builder {
	b.exceptions = append(b.exceptions, fns...)
	return b
}

// WithLogger sets the factory for the application logger. Without it the
// logger is a log.Manager configured from the "logging" section, with a
// stderr channel when that section is missing.
func (b *Builder) WithLogger(f LoggerFactory) *Builder {
	b.logger = f
	return b
}

// WithEnvironment forces the application environment, the equivalent of the
// --env console option. It also selects .env.{name} when that file exists.
func (b *Builder) WithEnvironment(name string) *Builder {
	b.envName = name
	return b
}

// WithEnvLookup replaces the process environment lookup, os.LookupEnv by
// default. It is meant for tests.
func (b *Builder) WithEnvLookup(lookup func(string) (string, bool)) *Builder {
	b.envLookup = lookup
	return b
}

// WithClock sets the clock the application clock is based on, chrono.System
// by default. It is meant for tests.
func (b *Builder) WithClock(c chrono.Clock) *Builder {
	b.clock = c
	return b
}

// inConsole marks the application as running a console command.
func (b *Builder) inConsole() *Builder {
	b.console = true
	return b
}

// WithConsoleMode marks the application as running in the console, so
// that App.RunningInConsole reports true: for a main function of your own
// that runs console work without RunConsole (a worker, a one-off script).
// RunConsole sets it itself, and APP_RUNNING_IN_CONSOLE=true in the
// environment does the same without code.
func (b *Builder) WithConsoleMode() *Builder { return b.inConsole() }

// WithShutdownTimeout bounds the graceful shutdown: how long RunConsole
// waits for deferred work and terminating callbacks after a command, and
// how long Serve waits for in-flight requests and then for the same work.
// The default is 10 seconds; ServeOptions.ShutdownTimeout overrides it for
// one server.
func (b *Builder) WithShutdownTimeout(d time.Duration) *Builder {
	b.shutdown = d
	return b
}

// WithDeferWorkers sets how many deferred callbacks may run at once. The
// default is runtime.GOMAXPROCS(0).
func (b *Builder) WithDeferWorkers(n int) *Builder {
	b.deferWorkers = n
	return b
}

// Booting adds callbacks that run before providers are booted.
func (b *Builder) Booting(fns ...func(app *App) error) *Builder {
	b.booting = append(b.booting, fns...)
	return b
}

// Booted adds callbacks that run after providers are booted.
func (b *Builder) Booted(fns ...func(app *App) error) *Builder {
	b.booted = append(b.booted, fns...)
	return b
}

// Create boots the application with a background context. See CreateContext.
func (b *Builder) Create() (*App, error) { return b.CreateContext(context.Background()) }

// MustCreate is like Create but panics on error.
func (b *Builder) MustCreate() *App {
	app, err := b.Create()
	if err != nil {
		panic(err)
	}
	return app
}

// CreateContext runs the bootstrappers (see the package documentation) and
// returns the booted application. ctx is passed to the providers' Boot
// methods. On success the application becomes the Default application.
func (b *Builder) CreateContext(ctx context.Context) (*App, error) {
	a := &App{
		paths:      b.paths,
		container:  container.New(),
		registered: map[string]bool{},
		booting:    append([]func(*App) error(nil), b.booting...),
		booted:     append([]func(*App) error(nil), b.booted...),
		commands:   append([]console.Command(nil), b.commands...),
	}
	a.deferPool = newDeferPool(b.deferWorkers, a)
	a.shutdownTimeout = b.shutdown
	if a.shutdownTimeout <= 0 {
		a.shutdownTimeout = defaultShutdownTimeout
	}

	steps := []func(context.Context, *App) error{
		b.loadEnvironment,
		b.loadConfiguration,
		b.handleExceptions,
		b.registerProviders,
		bootProviders,
		b.loadRoutes,
		seal,
	}
	for _, step := range steps {
		if err := step(ctx, a); err != nil {
			if a.logCloser != nil {
				err = stderrors.Join(err, a.logCloser.Close())
			}
			return nil, err
		}
	}
	setDefault(a)
	return a, nil
}

func (b *Builder) loadEnvironment(_ context.Context, a *App) error {
	e, err := env.Load(env.Options{
		Dir:         a.paths.envDir,
		File:        a.paths.envFile,
		Environment: b.envName,
		Lookup:      b.envLookup,
	})
	if err != nil {
		return fmt.Errorf("foundation: load environment: %w", err)
	}
	// Install it as the package default, so config hooks can call
	// env.String(...) the way the source config files call env().
	env.SetDefault(e)
	a.env = e
	a.envName = b.envName
	if a.envName == "" {
		a.envName = e.String("APP_ENV", "production")
	}
	a.console.Store(b.console || runningInConsoleFromEnv(e))
	return nil
}

func (b *Builder) loadConfiguration(_ context.Context, a *App) error {
	e := a.env
	a.config = config.New(map[string]any{
		"app": map[string]any{
			"name":              e.String("APP_NAME", "Golara"),
			"env":               a.envName,
			"debug":             e.Bool("APP_DEBUG", false),
			"url":               e.String("APP_URL", "http://localhost"),
			"asset_url":         e.String("ASSET_URL", ""),
			"editor":            e.String("APP_EDITOR", ""),
			"timezone":          e.String("APP_TIMEZONE", "UTC"),
			"locale":            e.String("APP_LOCALE", "en"),
			"fallback_locale":   e.String("APP_FALLBACK_LOCALE", "en"),
			"faker_locale":      e.String("APP_FAKER_LOCALE", "en_US"),
			"cipher":            "AES-256-CBC",
			"key":               e.String("APP_KEY", ""),
			"previous_keys":     stringsToAny(e.List("APP_PREVIOUS_KEYS", nil)),
			"maintenance":       map[string]any{"driver": e.String("APP_MAINTENANCE_DRIVER", "file"), "store": e.String("APP_MAINTENANCE_STORE", "database")},
			"running_tests":     a.envName == "testing",
			"framework_version": FrameworkVersion(),
		},
		"database": defaultDatabaseConfig(e, a),
		"queue":    defaultQueueConfig(e),
		"cache":    defaultCacheConfig(e, a.StoragePath()),
		"hashing":  defaultHashingConfig(e),
		"features": defaultFeaturesConfig(e),
		"bridge":   defaultBridgeConfig(e),
		"workflow": defaultWorkflowConfig(e),

		"filesystems": defaultFilesystemsConfig(e, a),
		"images":      defaultImagesConfig(e),
		"mail":        defaultMailConfig(e),
		"logging":     defaultLoggingConfig(e, a),

		"broadcasting": defaultBroadcastingConfig(e),
		// The source framework's config/session.php defaults, except the
		// driver: the source defaults to "database" because its application
		// skeleton ships the sessions migration. Golara keeps "file" until
		// its skeleton does; SESSION_DRIVER=database works once the table
		// exists (make:session-table).
		"session": map[string]any{
			"driver":          e.String("SESSION_DRIVER", "file"),
			"lifetime":        e.Int("SESSION_LIFETIME", 120),
			"expire_on_close": e.Bool("SESSION_EXPIRE_ON_CLOSE", false),
			"encrypt":         e.Bool("SESSION_ENCRYPT", false),
			"files":           a.StoragePath("framework", "sessions"),
			"connection":      e.String("SESSION_CONNECTION", ""),
			"table":           e.String("SESSION_TABLE", "sessions"),
			"path":            e.String("SESSION_PATH", "/"),
			"domain":          e.String("SESSION_DOMAIN", ""),
			"http_only":       e.Bool("SESSION_HTTP_ONLY", true),
			"same_site":       e.String("SESSION_SAME_SITE", "lax"),
			"partitioned":     e.Bool("SESSION_PARTITIONED_COOKIE", false),
			"secure":          e.Bool("SESSION_SECURE_COOKIE", false),
		},
	})
	if v, ok := e.Get("SESSION_COOKIE"); ok && v != "" {
		_ = a.config.Set("session.cookie", v)
	}
	for _, fn := range b.configs {
		if err := fn(a.config); err != nil {
			return fmt.Errorf("foundation: configure: %w", err)
		}
	}

	base := b.clock
	if base == nil {
		base = chrono.System()
	}
	tz := config.Get[string](a.config, "app.timezone")
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return fmt.Errorf("foundation: app.timezone: %w", err)
	}
	a.clock = tzClock{base: base, loc: loc}
	return nil
}

func stringsToAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func (b *Builder) handleExceptions(_ context.Context, a *App) error {
	if b.logger == nil {
		// Default: the log manager configured from the "logging" section,
		// falling back to a stderr channel when that section is missing.
		m, err := log.NewManager(a.config, log.WithClock(a.clock))
		if err != nil {
			return fmt.Errorf("foundation: logger: %w", err)
		}
		a.logManager = m
		a.logger = m.Logger()
		a.logCloser = m
		log.SetDefault(m)
	} else {
		a.logger = slog.Default()
		l, closer, err := b.logger(a)
		if err != nil {
			return fmt.Errorf("foundation: logger: %w", err)
		}
		if l != nil {
			a.logger = l
		}
		a.logCloser = closer
	}
	a.handler = errors.NewHandler(a.logger)
	a.registerCacheLeftovers() // before WithExceptions, which may override it
	// As in the source framework, errors that carry an HTTP status are
	// part of normal control flow and are not reported.
	errors.DontReport[*errors.HTTPError](a.handler)
	for _, fn := range b.exceptions {
		fn(a.handler)
	}
	return nil
}

func (b *Builder) registerProviders(ctx context.Context, a *App) error {
	c := a.container
	a.router = routing.New(routing.WithErrorHandler(a.renderError))
	container.Instance(c, a.router)
	container.Instance(c, a)
	container.Instance(c, a.config)
	container.Instance(c, a.env)
	container.Instance(c, a.handler)
	container.Instance(c, a.logger)
	if a.logManager != nil {
		container.Instance(c, a.logManager)
	}
	container.Instance[chrono.Clock](c, a.clock)
	if err := b.bootMaintenance(a); err != nil {
		return err
	}
	container.Instance(c, a.maintenance)
	if err := a.registerHTTPServices(); err != nil {
		return fmt.Errorf("foundation: %w", err)
	}
	if err := a.registerDatabase(); err != nil {
		return err
	}
	a.registerEvents()
	a.registerGate()
	if err := a.registerFeatures(); err != nil {
		return err
	}
	a.registerHash()
	a.registerQueue()
	if err := a.registerWorkflows(); err != nil {
		return err
	}
	if err := a.registerCache(); err != nil {
		return err
	}
	if err := a.registerFilesystem(); err != nil {
		return err
	}
	a.registerImages()
	if err := a.registerTranslation(); err != nil {
		return err
	}
	a.registerVite()
	a.registerMail()
	a.registerRedisLimiters()
	a.registerSessionDrivers()
	a.registerAuth()
	a.registerBroadcasting()
	a.registerNotifications()
	a.registerSchedule()
	a.scheduleWorkflows()

	for _, fn := range b.bindings {
		fn(c)
	}
	for _, p := range b.providers {
		if err := a.Register(ctx, p); err != nil {
			return err
		}
	}
	return a.checkDeferred()
}

func (b *Builder) loadRoutes(_ context.Context, a *App) error {
	// After the providers booted: a Bridge set in a Boot gets the
	// configured server-side rendering too.
	a.configureBridgeSSR()
	if err := b.installMiddleware(a); err != nil {
		return fmt.Errorf("foundation: middleware: %w", err)
	}
	for _, fn := range b.routing {
		fn(a.router)
	}
	// With app.debug, the debug page shows where a handler returned its
	// error; in production the handlers run unwrapped.
	a.router.SetErrorStacks(a.debug)
	if err := a.router.Compile(); err != nil {
		return fmt.Errorf("foundation: routes: %w", err)
	}
	return nil
}

func bootProviders(ctx context.Context, a *App) error {
	return a.boot(ctx)
}

func seal(_ context.Context, a *App) error {
	a.config.Freeze()
	// Error pages render the errors.<status> / errors.4xx / errors.5xx
	// views when the app has them, and the built-in page otherwise.
	a.errorView = http.ViewErrorPages
	if err := a.container.Seal(); err != nil {
		return fmt.Errorf("foundation: seal container: %w", err)
	}
	a.isBooted.Store(true)
	return a.runBooted()
}
