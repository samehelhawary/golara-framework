package foundation

import (
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	stdhttp "net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/database"

	"github.com/samehelhawary/golara-framework/routing"

	"github.com/samehelhawary/golara-framework/log"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/feature"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
	"github.com/samehelhawary/golara-framework/hash"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/image"
	"github.com/samehelhawary/golara-framework/internal/appdefault"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/translation"
	"github.com/samehelhawary/golara-framework/vite"
	"github.com/samehelhawary/golara-framework/workflow"
)

// VersionOverride replaces, when it is set, the framework version reported
// by FrameworkVersion and App.Version. Set it at build time with
// -ldflags "-X github.com/samehelhawary/golara-framework/foundation.VersionOverride=v1.2.3".
// When it is empty, the version is the one of the framework module the
// application was built with, from its build info ("(devel)" when the
// framework is the main module or replaced by a local directory). Code that
// shows the version calls FrameworkVersion.
var VersionOverride string

// moduleVersion is the framework module's version in the build info.
var moduleVersion = sync.OnceValue(func() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "(devel)"
	}
	const path = "github.com/samehelhawary/golara-framework"
	if bi.Main.Path == path {
		if v := bi.Main.Version; v != "" {
			return v
		}
		return "(devel)"
	}
	for _, d := range bi.Deps {
		if d.Path == path {
			if d.Replace != nil && d.Replace.Version == "" {
				return "(devel)"
			}
			if d.Replace != nil {
				return d.Replace.Version
			}
			return d.Version
		}
	}
	return "(devel)"
})

// FrameworkVersion returns the framework version, as App.Version does:
// VersionOverride when it is set, otherwise the framework module's version
// from the build info.
func FrameworkVersion() string {
	if VersionOverride != "" {
		return VersionOverride
	}
	return moduleVersion()
}

// ErrBooted is returned when an operation needs an application that has not
// booted yet, for example registering a provider after Create.
var ErrBooted = stderrors.New("foundation: application already booted")

// App is a booted application: its paths, environment, configuration,
// container, logger and error handler. Create one with Configure(...).Create().
type App struct {
	paths   paths
	envName string
	console atomic.Bool

	env        *env.Env
	config     *config.Repository
	container  *container.Container
	logger     *slog.Logger
	logManager *log.Manager
	router     *routing.Router
	// wrapMu guards wrappers and wrapped: the WrapHandler middleware and
	// the handler built with them.
	wrapMu    sync.Mutex
	wrappers  []func(stdhttp.Handler) stdhttp.Handler
	wrapped   stdhttp.Handler
	logCloser io.Closer
	handler   *errors.Handler
	clock     chrono.Clock

	providers  []Provider
	registered map[string]bool
	booting    []func(*App) error
	booted     []func(*App) error
	isBooted   atomic.Bool

	termMu      sync.Mutex
	terminating []func(context.Context) error

	deferPool *deferPool
	// shutdownTimeout bounds RunConsole's and Serve's graceful shutdown.
	shutdownTimeout time.Duration
	shutdown        sync.Once
	shutErr         error

	maintenance maintenance.Mode
	events      *events.Dispatcher
	queue       *queue.Manager
	bus         *bus.Dispatcher
	redis       *redis.Manager
	cache       *cache.Manager
	gate        *gate.Gate
	features    *feature.Manager
	workflows   *workflow.Manager
	hash        *hash.Manager
	storage     *filesystem.Manager
	images      *image.Manager
	translator  *translation.Translator
	vite        *vite.Vite
	broadcast   *broadcast.Manager
	auth        *authServices

	encrypter    *crypt.Encrypter
	encrypterErr error
	sessions     *session.Manager
	db           *database.Manager
	stickyDB     bool
	limiter      *ratelimit.Limiter

	// debug is app.debug, read once at boot; errorView renders error
	// pages with the errors.* views (http.ViewErrorPages).
	debug       bool
	errorView   func(c *http.Ctx, status int, err error) (bool, error)
	commands    []console.Command
	consoleOnce sync.Once
	consoleApp  *console.Application
	consoleErr  error
	aboutMu     sync.Mutex
	abouts      []aboutSection
}

type paths struct {
	base, bootstrap, config, database, lang, public, resources, storage, envDir, envFile string
}

func defaultPaths(base string) paths {
	return paths{
		base:      base,
		bootstrap: filepath.Join(base, "bootstrap"),
		config:    filepath.Join(base, "config"),
		database:  filepath.Join(base, "database"),
		lang:      filepath.Join(base, "lang"),
		public:    filepath.Join(base, "public"),
		resources: filepath.Join(base, "resources"),
		storage:   filepath.Join(base, "storage"),
		envDir:    base,
		envFile:   ".env",
	}
}

func join(root string, sub []string) string {
	if len(sub) == 0 {
		return root
	}
	return filepath.Join(append([]string{root}, sub...)...)
}

// BasePath returns the application root, joined with the optional sub-path.
func (a *App) BasePath(sub ...string) string { return join(a.paths.base, sub) }

// BootstrapPath returns the bootstrap directory, joined with the optional sub-path.
func (a *App) BootstrapPath(sub ...string) string { return join(a.paths.bootstrap, sub) }

// ConfigPath returns the config directory, joined with the optional sub-path.
func (a *App) ConfigPath(sub ...string) string { return join(a.paths.config, sub) }

// DatabasePath returns the database directory, joined with the optional sub-path.
func (a *App) DatabasePath(sub ...string) string { return join(a.paths.database, sub) }

// LangPath returns the language files directory, joined with the optional sub-path.
func (a *App) LangPath(sub ...string) string { return join(a.paths.lang, sub) }

// PublicPath returns the public web root, joined with the optional sub-path.
func (a *App) PublicPath(sub ...string) string { return join(a.paths.public, sub) }

// ResourcePath returns the resources directory, joined with the optional sub-path.
func (a *App) ResourcePath(sub ...string) string { return join(a.paths.resources, sub) }

// StoragePath returns the storage directory, joined with the optional sub-path.
func (a *App) StoragePath(sub ...string) string { return join(a.paths.storage, sub) }

// EnvironmentPath returns the directory that holds the environment file.
func (a *App) EnvironmentPath() string { return a.paths.envDir }

// EnvironmentFile returns the name of the environment file, ".env" by default.
func (a *App) EnvironmentFile() string { return a.paths.envFile }

// EnvironmentFilePath returns the full path of the environment file that was
// loaded, or of the default file when none was found.
func (a *App) EnvironmentFilePath() string {
	if p := a.env.Path(); p != "" {
		return p
	}
	return filepath.Join(a.paths.envDir, a.paths.envFile)
}

// Environment returns the application environment, for example "local" or
// "production". It comes from Builder.WithEnvironment, else APP_ENV, else
// "production".
func (a *App) Environment() string { return a.envName }

// IsEnvironment reports whether the environment matches any of the patterns.
// A pattern may use '*' as a wildcard, for example "local*".
func (a *App) IsEnvironment(patterns ...string) bool {
	for _, p := range patterns {
		if str.Is(p, a.envName) {
			return true
		}
	}
	return false
}

// IsLocal reports whether the environment is "local".
func (a *App) IsLocal() bool { return a.envName == "local" }

// IsProduction reports whether the environment is "production".
func (a *App) IsProduction() bool { return a.envName == "production" }

// RunningUnitTests reports whether the environment is "testing".
func (a *App) RunningUnitTests() bool { return a.envName == "testing" }

// RunningInConsole reports whether the application runs a console command.
// RunConsole sets it; Builder.WithConsoleMode sets it for a main function
// of your own, and APP_RUNNING_IN_CONSOLE=true forces it on.
func (a *App) RunningInConsole() bool { return a.console.Load() }

// setRunningInConsole marks the application as running a console command.
func (a *App) setRunningInConsole(v bool) { a.console.Store(v) }

// IsDebug reports whether debug mode is on (config app.debug).
func (a *App) IsDebug() bool { return config.Get[bool](a.config, "app.debug") }

// IsBooted reports whether Create has finished booting the application.
func (a *App) IsBooted() bool { return a.isBooted.Load() }

// Version returns the framework version.
func (a *App) Version() string { return FrameworkVersion() }

// Env returns the loaded environment variables.
func (a *App) Env() *env.Env { return a.env }

// Config returns the configuration repository. It is frozen after boot.
func (a *App) Config() *config.Repository { return a.config }

// Container returns the service container. It is sealed after boot.
func (a *App) Container() *container.Container { return a.container }

// Logger returns the application logger.
func (a *App) Logger() *slog.Logger { return a.logger }

// ErrorHandler returns the error reporting handler.
func (a *App) ErrorHandler() *errors.Handler { return a.handler }

// Clock returns the application clock. Its times are in the configured
// timezone (config app.timezone).
func (a *App) Clock() chrono.Clock { return a.clock }

// Report sends err to the error handler.
func (a *App) Report(ctx context.Context, err error) { a.handler.Report(ctx, err) }

// tzClock returns the times of an underlying clock in a fixed location.
type tzClock struct {
	base chrono.Clock
	loc  *time.Location
}

func (c tzClock) Now() time.Time { return c.base.Now().In(c.loc) }

type appKey struct{}

// WithApp returns a copy of ctx that carries app.
func WithApp(ctx context.Context, app *App) context.Context {
	if app != nil && app.db != nil {
		// Strata models, seeders and the exists/unique rules use the
		// database of the application in their context.
		ctx = database.WithManager(ctx, app.db)
	}
	if app != nil && app.clock != nil && !chrono.HasClock(ctx) {
		// chrono.Now(ctx) reads the application clock, in app.timezone.
		ctx = chrono.WithClock(ctx, app.clock)
	}
	// events.Dispatch, bus.Dispatch and the broadcast functions use the
	// application of their context, not the default one: with tests in
	// parallel, the default is whichever application booted last.
	if app != nil && app.events != nil {
		ctx = events.WithDispatcher(ctx, app.events)
	}
	if app != nil && app.bus != nil {
		ctx = bus.WithDispatcher(ctx, app.bus)
	}
	if app != nil && app.broadcast != nil {
		ctx = broadcast.WithManager(ctx, app.broadcast)
	}
	return context.WithValue(ctx, appKey{}, app)
}

// FromContext returns the application in ctx, or else the default application.
func FromContext(ctx context.Context) *App {
	if a, ok := ctx.Value(appKey{}).(*App); ok {
		return a
	}
	return Default()
}

var defaultApp atomic.Pointer[App]

// Default returns the application most recently created, the equivalent of
// the source framework's app() helper, or nil before any Create. Prefer
// passing *App or ctx explicitly; Default exists for facade-style helpers.
// Because it is process-wide, tests that create applications must not run
// in parallel when they rely on it.
func Default() *App { return defaultApp.Load() }

// setDefault replaces the default application. Create calls it.
func setDefault(app *App) { defaultApp.Store(app) }

func init() {
	appdefault.Set = func(app any) {
		a, _ := app.(*App)
		setDefault(a)
	}
}

func runningInConsoleFromEnv(e *env.Env) bool {
	if v, ok := e.Get("APP_RUNNING_IN_CONSOLE"); ok {
		return v == "true" || v == "1"
	}
	return false
}

// absolute makes p absolute, resolving it against the working directory.
func absolute(p string) string {
	if p == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "."
		}
		return wd
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// LogManager returns the log manager, or nil when a custom logger was set
// with Builder.WithLogger.
func (a *App) LogManager() *log.Manager { return a.logManager }
