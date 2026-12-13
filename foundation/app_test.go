package foundation

import (
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// noEnv is an environment lookup that sees no process variables, so tests do
// not depend on the machine they run on.
func noEnv(string) (string, bool) { return "", false }

func lookupOf(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

func newBuilder(t testing.TB, opts ...PathOption) *Builder {
	t.Helper()
	return Configure(append([]PathOption{UseBasePath(t.TempDir())}, opts...)...).WithEnvLookup(noEnv)
}

func mustCreate(t testing.TB, b *Builder) *App {
	t.Helper()
	app, err := b.Create()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return app
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPaths(t *testing.T) {
	base := t.TempDir()
	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv))
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"base", app.BasePath(), base},
		{"base sub", app.BasePath("a", "b"), filepath.Join(base, "a", "b")},
		{"bootstrap", app.BootstrapPath("cache"), filepath.Join(base, "bootstrap", "cache")},
		{"config", app.ConfigPath(), filepath.Join(base, "config")},
		{"database", app.DatabasePath("db.sqlite"), filepath.Join(base, "database", "db.sqlite")},
		{"lang", app.LangPath("en"), filepath.Join(base, "lang", "en")},
		{"public", app.PublicPath("index.html"), filepath.Join(base, "public", "index.html")},
		{"resources", app.ResourcePath("views"), filepath.Join(base, "resources", "views")},
		{"storage", app.StoragePath("logs"), filepath.Join(base, "storage", "logs")},
		{"env dir", app.EnvironmentPath(), base},
		{"env file", app.EnvironmentFile(), ".env"},
		{"env file path", app.EnvironmentFilePath(), filepath.Join(base, ".env")},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestCustomPaths(t *testing.T) {
	// Source: FoundationApplicationTest::testUseConfigPath and the env-path tests.
	base := t.TempDir()
	abs := filepath.Join(t.TempDir(), "elsewhere")
	app := mustCreate(t, Configure(
		UseBasePath(base),
		UseConfigPath("settings"),
		UseStoragePath(abs),
		UseBootstrapPath("boot"),
		UseDatabasePath("db"),
		UseLangPath("i18n"),
		UsePublicPath("web"),
		UseResourcePath("res"),
		UseEnvironmentPath("envs"),
		UseEnvironmentFile(".env.custom"),
	).WithEnvLookup(noEnv))
	checks := map[string][2]string{
		"config":    {app.ConfigPath(), filepath.Join(base, "settings")},
		"storage":   {app.StoragePath(), abs},
		"bootstrap": {app.BootstrapPath(), filepath.Join(base, "boot")},
		"database":  {app.DatabasePath(), filepath.Join(base, "db")},
		"lang":      {app.LangPath(), filepath.Join(base, "i18n")},
		"public":    {app.PublicPath(), filepath.Join(base, "web")},
		"resources": {app.ResourcePath(), filepath.Join(base, "res")},
		"envdir":    {app.EnvironmentPath(), filepath.Join(base, "envs")},
		"envfile":   {app.EnvironmentFile(), ".env.custom"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
}

func TestBasePathAfterCustomPathKeepsCustom(t *testing.T) {
	base := t.TempDir()
	b := Configure(UseStoragePath("/var/storage"), UseBasePath(base))
	if b.paths.storage != filepath.Join(absolute(""), "/var/storage") && b.paths.storage != "/var/storage" {
		t.Errorf("custom storage path was overwritten: %q", b.paths.storage)
	}
	if b.paths.config != filepath.Join(base, "config") {
		t.Errorf("config = %q, want under new base", b.paths.config)
	}
}

func TestEnvironment(t *testing.T) {
	// Source: FoundationApplicationTest::testEnvironment, testEnvironmentHelpers
	tests := []struct {
		name       string
		vars       map[string]string
		forced     string
		want       string
		local      bool
		production bool
		testing    bool
	}{
		{"default production", nil, "", "production", false, true, false},
		{"from APP_ENV", map[string]string{"APP_ENV": "local"}, "", "local", true, false, false},
		{"testing", map[string]string{"APP_ENV": "testing"}, "", "testing", false, false, true},
		{"forced wins", map[string]string{"APP_ENV": "local"}, "staging", "staging", false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBuilder(t).WithEnvLookup(lookupOf(tt.vars))
			if tt.forced != "" {
				b.WithEnvironment(tt.forced)
			}
			app := mustCreate(t, b)
			if app.Environment() != tt.want {
				t.Errorf("Environment = %q, want %q", app.Environment(), tt.want)
			}
			if app.IsLocal() != tt.local || app.IsProduction() != tt.production || app.RunningUnitTests() != tt.testing {
				t.Errorf("helpers: local=%v production=%v testing=%v", app.IsLocal(), app.IsProduction(), app.RunningUnitTests())
			}
			if got := config.Get[string](app.Config(), "app.env"); got != tt.want {
				t.Errorf("app.env = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsEnvironmentPatterns(t *testing.T) {
	// Source: FoundationApplicationTest::testEnvironment
	app := mustCreate(t, newBuilder(t).WithEnvironment("foo"))
	tests := []struct {
		patterns []string
		want     bool
	}{
		{[]string{"foo"}, true},
		{[]string{"f*"}, true},
		{[]string{"bar"}, false},
		{[]string{"bar", "foo"}, true},
		{[]string{"bar", "fo*"}, true},
		{[]string{"*"}, true},
		{nil, false},
	}
	for _, tt := range tests {
		if got := app.IsEnvironment(tt.patterns...); got != tt.want {
			t.Errorf("IsEnvironment(%v) = %v, want %v", tt.patterns, got, tt.want)
		}
	}
}

func TestDebugAndConsole(t *testing.T) {
	// Source: FoundationApplicationTest::testDebugHelper
	app := mustCreate(t, newBuilder(t))
	if app.IsDebug() || app.RunningInConsole() {
		t.Error("debug and console should default to false")
	}
	app.setRunningInConsole(true)
	if !app.RunningInConsole() {
		t.Error("setRunningInConsole(true) not applied")
	}

	app = mustCreate(t, newBuilder(t).WithEnvLookup(lookupOf(map[string]string{
		"APP_DEBUG": "true", "APP_RUNNING_IN_CONSOLE": "true",
	})))
	if !app.IsDebug() || !app.RunningInConsole() {
		t.Error("APP_DEBUG / APP_RUNNING_IN_CONSOLE not applied")
	}
	if !mustCreate(t, newBuilder(t).inConsole()).RunningInConsole() {
		t.Error("InConsole not applied")
	}
}

// A main function of its own marks console mode with WithConsoleMode.
func TestWithConsoleMode(t *testing.T) {
	if mustCreate(t, newBuilder(t)).RunningInConsole() {
		t.Fatal("console mode should be off by default")
	}
	if !mustCreate(t, newBuilder(t).WithConsoleMode()).RunningInConsole() {
		t.Error("WithConsoleMode not applied")
	}
}

func TestEnvFileAndConfig(t *testing.T) {
	base := t.TempDir()
	writeFile(t, filepath.Join(base, ".env"), "APP_NAME=Shop\nAPP_ENV=local\nAPP_DEBUG=true\nAPP_TIMEZONE=Europe/Paris\nAPP_PREVIOUS_KEYS=a,b\n")
	writeFile(t, filepath.Join(base, ".env.staging"), "APP_NAME=StagingShop\n")

	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv).
		WithConfig(func(r *config.Repository) error { return r.Set("shop.currency", "EUR") }))
	cfg := app.Config()
	if got := config.Get[string](cfg, "app.name"); got != "Shop" {
		t.Errorf("app.name = %q", got)
	}
	if app.Environment() != "local" || !app.IsDebug() {
		t.Errorf("env=%q debug=%v", app.Environment(), app.IsDebug())
	}
	if got := config.Get[string](cfg, "shop.currency"); got != "EUR" {
		t.Errorf("shop.currency = %q", got)
	}
	if got, _ := cfg.Slice("app.previous_keys"); len(got) != 2 {
		t.Errorf("previous_keys = %v", got)
	}
	if loc := app.Clock().Now().Location().String(); loc != "Europe/Paris" {
		t.Errorf("clock location = %q", loc)
	}
	if !cfg.Frozen() {
		t.Error("config should be frozen after boot")
	}
	if app.EnvironmentFilePath() != filepath.Join(base, ".env") {
		t.Errorf("EnvironmentFilePath = %q", app.EnvironmentFilePath())
	}

	// --env selects .env.{name} instead of .env.
	staging := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv).WithEnvironment("staging"))
	if got := config.Get[string](staging.Config(), "app.name"); got != "StagingShop" {
		t.Errorf("staging app.name = %q", got)
	}
}

func TestCreateErrors(t *testing.T) {
	boom := stderrors.New("boom")
	tests := []struct {
		name string
		b    func(t *testing.T) *Builder
	}{
		{"bad env file", func(t *testing.T) *Builder {
			base := t.TempDir()
			writeFile(t, filepath.Join(base, ".env"), "KEY=\"unterminated\n")
			return Configure(UseBasePath(base)).WithEnvLookup(noEnv)
		}},
		{"config hook", func(t *testing.T) *Builder {
			return newBuilder(t).WithConfig(func(*config.Repository) error { return boom })
		}},
		{"bad timezone", func(t *testing.T) *Builder {
			return newBuilder(t).WithEnvLookup(lookupOf(map[string]string{"APP_TIMEZONE": "Mars/Base"}))
		}},
		{"logger factory", func(t *testing.T) *Builder {
			return newBuilder(t).WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return nil, nil, boom })
		}},
		{"provider register", func(t *testing.T) *Builder {
			return newBuilder(t).WithProviders(ProviderFunc(func(context.Context, *App) error { return boom }))
		}},
		{"provider boot", func(t *testing.T) *Builder {
			return newBuilder(t).WithProviders(&bootFail{err: boom})
		}},
		{"booting callback", func(t *testing.T) *Builder {
			return newBuilder(t).Booting(func(*App) error { return boom })
		}},
		{"booted callback", func(t *testing.T) *Builder {
			return newBuilder(t).Booted(func(*App) error { return boom })
		}},
		{"seal fails on missing dependency", func(t *testing.T) *Builder {
			return newBuilder(t).WithBindings(func(c *container.Container) {
				container.Singleton(c, func(r container.Resolver) (*service, error) {
					_, err := container.Make[*missing](r)
					return &service{}, err
				})
			})
		}},
		{"deferred provider without binding", func(t *testing.T) *Builder {
			return newBuilder(t).WithProviders(&lazyProvider{skip: true})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.b(t).Create(); err == nil {
				t.Fatal("Create succeeded, want error")
			}
		})
	}
}

func TestCreateErrorClosesLogger(t *testing.T) {
	closer := &countCloser{}
	_, err := newBuilder(t).
		WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return slog.New(slog.DiscardHandler), closer, nil }).
		WithProviders(ProviderFunc(func(context.Context, *App) error { return stderrors.New("fail") })).
		Create()
	if err == nil || closer.n != 1 {
		t.Errorf("err=%v closes=%d, want error and 1 close", err, closer.n)
	}
}

func TestMustCreatePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("MustCreate did not panic")
		}
	}()
	newBuilder(t).WithConfig(func(*config.Repository) error { return stderrors.New("x") }).MustCreate()
}

func TestBaseBindings(t *testing.T) {
	// Source: FoundationApplicationTest::testCoreContainerAliasesAreRegisteredByDefault
	app := newBuilder(t).MustCreate()
	c := app.Container()
	if container.MustMake[*App](c) != app {
		t.Error("*App not bound")
	}
	if container.MustMake[*config.Repository](c) != app.Config() {
		t.Error("*config.Repository not bound")
	}
	if container.MustMake[*env.Env](c) != app.Env() {
		t.Error("*env.Env not bound")
	}
	if container.MustMake[*errors.Handler](c) != app.ErrorHandler() {
		t.Error("*errors.Handler not bound")
	}
	if container.MustMake[*slog.Logger](c) != app.Logger() {
		t.Error("*slog.Logger not bound")
	}
	if container.MustMake[chrono.Clock](c) != app.Clock() {
		t.Error("chrono.Clock not bound")
	}
	if !c.Sealed() || !app.IsBooted() {
		t.Error("container should be sealed and app booted")
	}
	if Default() != app || FromContext(context.Background()) != app {
		t.Error("Create should set the default app")
	}
	other := &App{}
	if FromContext(WithApp(context.Background(), other)) != other {
		t.Error("WithApp/FromContext broken")
	}
	// In the framework's own tests it is the main module: "(devel)".
	if v := app.Version(); v != "(devel)" {
		t.Errorf("Version() = %q, want (devel)", v)
	}
	// FrameworkVersion is what code without the App shows (the starter
	// templates); it must never be empty like the Version override.
	if v := FrameworkVersion(); v != "(devel)" {
		t.Errorf("FrameworkVersion() = %q, want (devel)", v)
	}
	VersionOverride = "v1.2.3"
	defer func() { VersionOverride = "" }()
	if v := app.Version(); v != "v1.2.3" {
		t.Errorf("Version() with -X = %q", v)
	}
	if v := FrameworkVersion(); v != "v1.2.3" {
		t.Errorf("FrameworkVersion() with -X = %q", v)
	}
}

func TestClockAndLoggerOverrides(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	logger := slog.New(slog.DiscardHandler)
	app := mustCreate(t, newBuilder(t).
		WithClock(chrono.NewFake(fixed)).
		WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return logger, nil, nil }))
	if !app.Clock().Now().Equal(fixed) {
		t.Errorf("clock = %v", app.Clock().Now())
	}
	if app.Logger() != logger {
		t.Error("logger factory not applied")
	}
	// A factory returning a nil logger keeps the default.
	app = mustCreate(t, newBuilder(t).WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return nil, nil, nil }))
	if app.Logger() != slog.Default() {
		t.Error("nil logger should fall back to slog.Default")
	}
}

type recLogger struct{ msgs []string }

func (r *recLogger) Enabled(context.Context, slog.Level) bool { return true }
func (r *recLogger) Handle(_ context.Context, rec slog.Record) error {
	r.msgs = append(r.msgs, rec.Message)
	return nil
}
func (r *recLogger) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *recLogger) WithGroup(string) slog.Handler      { return r }

type ignored struct{}

func (ignored) Error() string { return "ignored" }

func TestWithExceptions(t *testing.T) {
	rec := &recLogger{}
	app := mustCreate(t, newBuilder(t).
		WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return slog.New(rec), nil, nil }).
		WithExceptions(func(h *errors.Handler) { errors.DontReport[ignored](h) }))
	app.Report(context.Background(), ignored{})
	app.Report(context.Background(), stderrors.New("reported"))
	if strings.Join(rec.msgs, ",") != "reported" {
		t.Errorf("logged = %v", rec.msgs)
	}
}

type countCloser struct{ n int }

func (c *countCloser) Close() error { c.n++; return nil }

type service struct{}
type missing struct{}
