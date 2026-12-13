package testing

import (
	"context"
	stdhttp "net/http"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/internal/appdefault"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// App is an application under test: the booted *foundation.App plus the
// state of the test's HTTP client (default headers, cookies, the user
// acting on requests) and the fake clock the app reads.
//
// Each test builds its own App with NewApp, so tests that call t.Parallel
// do not share containers, clocks, cookies or fakes. An App's request
// methods are not safe for concurrent use within one test.
type App struct {
	*foundation.App

	t     TB
	clock *chrono.Fake
	// dbCtx carries the test transactions (RefreshDatabase,
	// DatabaseTransactions); nil without them.
	dbCtx context.Context

	client clientState
	// skip is the middleware WithoutMiddleware turned off; nil until then.
	skip *middlewareSkip
}

// Option configures NewApp. Options run on the builder before the
// application is created, so swaps land before the container seals.
type Option func(s *setup)

type setup struct {
	t       TB
	b       *foundation.Builder
	envName string
	clock   *chrono.Fake
	after   []func(a *App)
}

// Config sets a configuration value before providers boot, as the source
// framework's config()->set() in setUp does.
func Config(key string, value any) Option {
	return func(s *setup) {
		s.b.WithConfig(func(r *config.Repository) error {
			return r.Set(key, value)
		})
	}
}

// Environment names the environment the app boots in. The default is
// "testing", which loads .env.testing when present and skips CSRF checks.
func Environment(name string) Option { return func(s *setup) { s.envName = name } }

// Swap binds v as the T the container resolves, replacing the app's own
// binding (the source framework's $this->swap / $this->instance). It runs
// after the providers register and before they boot, so providers that
// resolve T in Boot see v.
func Swap[T any](v T, opts ...container.Option) Option {
	return func(s *setup) {
		s.b.Booting(func(app *foundation.App) error {
			container.Instance(app.Container(), v, opts...)
			return nil
		})
	}
}

// Bindings runs fn on the container after the providers register and
// before they boot, for test bindings that need more than Swap.
func Bindings(fn func(c *container.Container)) Option {
	return func(s *setup) {
		s.b.Booting(func(app *foundation.App) error {
			fn(app.Container())
			return nil
		})
	}
}

// Builder gives fn the application builder, for configuration the other
// options do not cover.
func Builder(fn func(b *foundation.Builder)) Option { return func(s *setup) { fn(s.b) } }

// At starts the app's clock at t instead of the current time. The clock
// keeps ticking until FreezeTime.
func At(t time.Time) Option { return func(s *setup) { s.clock.Set(t) } }

// Then runs fn on the App once it is booted, before NewApp returns.
func Then(fn func(a *App)) Option { return func(s *setup) { s.after = append(s.after, fn) } }

// NewApp boots the application that build configures, in the testing
// environment, and shuts it down when the test ends. With a nil build it
// boots a bare application whose base path is a temporary directory.
//
// The app reads a fake clock that ticks with real time until the test
// freezes or moves it (FreezeTime, Travel, TravelTo). The app becomes the
// default application (foundation.Default) until the test ends; tests
// that rely on the default application should not run in parallel.
func NewApp(t TB, build func() *foundation.Builder, opts ...Option) *App {
	t.Helper()
	var b *foundation.Builder
	if build != nil {
		b = build()
	}
	if b == nil {
		b = foundation.Configure(foundation.UseBasePath(tempDir(t)))
	}
	clock := chrono.NewFake(time.Now())
	clock.Resume()
	s := &setup{t: t, b: b, envName: "testing", clock: clock}
	for _, o := range opts {
		o(s)
	}
	b.WithEnvironment(s.envName).WithClock(clock)

	prev := foundation.Default()
	fa, err := b.CreateContext(context.Background())
	if err != nil {
		t.Fatalf("testing: boot the application: %v", err)
		return nil
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := fa.Shutdown(ctx); err != nil {
			t.Errorf("testing: shut the application down: %v", err)
		}
		if foundation.Default() == fa {
			appdefault.Set(prev)
		}
	})
	a := &App{App: fa, t: t, clock: clock}
	a.client.reset()
	// Requests carry their app and its database manager, so
	// foundation.FromContext and Strata find this one even when tests run
	// in parallel.
	a.WithContext(func(ctx context.Context) context.Context {
		return database.WithManager(foundation.WithApp(ctx, fa), fa.DB())
	})
	for _, fn := range s.after {
		fn(a)
	}
	return a
}

// T returns the test the App reports to.
func (a *App) T() TB { return a.t }

// Context returns a context carrying the application, its clock and
// whatever requests carry (the test transaction under RefreshDatabase,
// values added with WithContext), for calling application code directly
// from a test. chrono.Now(ctx) follows FreezeTime and Travel.
func (a *App) Context() context.Context {
	return a.requestContext()
}

// Make resolves T from the application container, failing the test when
// it cannot (the source framework's $this->app->make).
func Make[T any](a *App) T {
	a.t.Helper()
	v, err := container.Make[T](a.Container())
	if err != nil {
		a.t.Fatalf("testing: resolve %T: %v", v, err)
	}
	return v
}

// Clock returns the fake clock the application reads.
func (a *App) Clock() *chrono.Fake { return a.clock }

// FreezeTime stops the app's clock at its current reading and returns it
// (the source framework's freezeTime).
func (a *App) FreezeTime() time.Time { return a.clock.Freeze() }

// FreezeSecond freezes the clock at the start of the current second.
func (a *App) FreezeSecond() time.Time {
	now := a.clock.Freeze().Truncate(time.Second)
	a.clock.Set(now)
	return now
}

// FreezeUUIDs makes str.UUIDFor, UUID7For and OrderedUUIDFor return one
// fixed UUID, which it returns, on every context of this App: its
// requests and Context(). Unlike str.FreezeUUIDs it changes nothing
// outside the test, so the test can run in parallel. Framework IDs made
// with a context, such as model unique IDs, queued job UUIDs and
// notification IDs, follow it.
func (a *App) FreezeUUIDs() uuid.UUID {
	u := str.UUID()
	a.WithContext(func(ctx context.Context) context.Context {
		return str.WithUUIDs(ctx, func() uuid.UUID { return u })
	})
	return u
}

// FreezeULIDs is FreezeUUIDs for str.ULIDFor.
func (a *App) FreezeULIDs() ulid.ULID {
	u := str.ULID()
	a.WithContext(func(ctx context.Context) context.Context {
		return str.WithULIDs(ctx, func() ulid.ULID { return u })
	})
	return u
}

// Travel moves the app's clock by d and returns the new time.
func (a *App) Travel(d time.Duration) time.Time { return a.clock.Travel(d) }

// TravelTo moves the app's clock to t. With fn, the clock moves to t only
// while fn runs and then returns to where it was.
func (a *App) TravelTo(t time.Time, fn ...func()) {
	if len(fn) == 0 {
		a.clock.Set(t)
		return
	}
	was := a.clock.Now()
	a.clock.Set(t)
	defer a.clock.Set(was)
	for _, f := range fn {
		f()
	}
}

// TravelBack returns the app's clock to the real current time, ticking.
func (a *App) TravelBack() {
	a.clock.Set(time.Now())
	a.clock.Resume()
}

// Handler returns the application's HTTP handler, for tests that drive it
// with their own requests.
func (a *App) Handler() stdhttp.Handler { return a.App.Handler() }
