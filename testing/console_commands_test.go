package testing

import (
	"runtime"
	"strconv"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// The tests below port the source framework's
// tests/Testing/Console/ConfigShowCommandTest and RouteListCommandTest,
// running foundation's config:show and route:list through PendingCommand.

type configShowStruct struct{}

func configShowApp(t *stdtesting.T, opts ...Option) *App {
	t.Helper()
	t.Setenv("COLUMNS", "64")
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv)
	}, opts...)
}

// Source: ConfigShowCommandTest::testDisplayConfig. Go maps are not
// ordered, so the keys are listed sorted rather than in insertion order.
func TestConfigShowDisplaysConfig(t *stdtesting.T) {
	app := configShowApp(t, Config("test", map[string]any{
		"string":      "Test",
		"int":         1,
		"float":       1.2,
		"boolean":     true,
		"null":        nil,
		"array":       []any{"foundation.configShowCommand"},
		"empty_array": []any{},
		"assoc_array": map[string]any{"foo": "bar"},
		"class":       configShowStruct{},
	}))
	app.Command("config:show test").
		AssertSuccessful().
		ExpectsOutput("  test .......................................................  ").
		ExpectsOutput("  array ⇁ 0 ..................... foundation.configShowCommand  ").
		ExpectsOutput("  assoc_array ⇁ foo ...................................... bar  ").
		ExpectsOutput("  boolean ............................................... true  ").
		ExpectsOutput("  class ............................. testing.configShowStruct  ").
		ExpectsOutput("  empty_array ............................................. []  ").
		ExpectsOutput("  float .................................................. 1.2  ").
		ExpectsOutput("  int ...................................................... 1  ").
		ExpectsOutput("  null .................................................. null  ").
		ExpectsOutput("  string ................................................ Test  ")
}

// Source: ConfigShowCommandTest::testDisplayNestedConfigItems
func TestConfigShowDisplaysNestedItems(t *stdtesting.T) {
	app := configShowApp(t, Config("test", map[string]any{"nested": map[string]any{"foo": "bar"}}))
	app.Command("config:show", "test.nested").
		AssertSuccessful().
		ExpectsOutput("  test.nested ................................................  ").
		ExpectsOutput("  foo .................................................... bar  ")
}

// Source: ConfigShowCommandTest::testDisplaySingleValue
func TestConfigShowDisplaysSingleValue(t *stdtesting.T) {
	app := configShowApp(t, Config("foo", "bar"))
	app.Command("config:show foo").
		AssertSuccessful().
		ExpectsOutput("  foo .................................................... bar  ")
}

// Source: ConfigShowCommandTest::testDisplayErrorIfConfigDoesNotExist
func TestConfigShowFailsForMissingConfig(t *stdtesting.T) {
	app := configShowApp(t)
	app.Command("config:show invalid").
		AssertFailed().
		ExpectsOutputToContain("Configuration file or key invalid does not exist.")
}

type fooController struct{}

func (fooController) Show(*http.Ctx) error   { return nil }
func (fooController) Invoke(*http.Ctx) error { return nil }

// routeListApp builds an app whose routes fn registers, with the
// terminal width the source's resolveTerminalWidthUsing sets.
func routeListApp(t *stdtesting.T, width int, fn func(r *routing.Router)) *App {
	t.Helper()
	t.Setenv("COLUMNS", strconv.Itoa(width))
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(fn)
	}, Config("filesystems.disks.local.serve", false))
}

func noop(*http.Ctx) error { return nil }

// here returns the file:line of its caller's next line, where the tests
// define the closure route whose path route:list should show.
func here() string {
	_, _, line, _ := runtime.Caller(1)
	return "console_commands_test.go:" + strconv.Itoa(line+1)
}

// Source: RouteListCommandTest::testDisplayRoutesForCli
func TestRouteListDisplaysRoutes(t *stdtesting.T) {
	var closureLine string
	app := routeListApp(t, 200, func(r *routing.Router) {
		closureLine = here()
		r.Get("/", func(*http.Ctx) error { return nil })
		r.Get("closure", func(*http.Ctx) error { return nil })
		r.Get("controller-method/{user}", fooController{}.Show)
		r.Post("controller-invokable", fooController{}.Invoke)
		r.Domain("{account}.example.com").Group(func(r *routing.Router) {
			r.Get("/", func(*http.Ctx) error { return nil })
			r.Get("user/{id}", func(*http.Ctx) error { return nil }).As("user.show").Middleware("web")
		})
	})
	app.Command("route:list").
		AssertSuccessful().
		ExpectsOutputToContain("GET|HEAD").
		ExpectsOutputToContain("closure").
		ExpectsOutputToContain("controller-invokable").
		ExpectsOutputToContain("controller-method/{user}").
		ExpectsOutputToContain(closureLine).
		ExpectsOutputToContain("Showing [6] routes")
}

// Source: RouteListCommandTest::testDisplayRoutesForCliInVerboseMode
func TestRouteListDisplaysRoutesVerbose(t *stdtesting.T) {
	var closureLine string
	app := routeListApp(t, 200, func(r *routing.Router) {
		closureLine = here()
		r.Get("closure", func(*http.Ctx) error { return nil })
		r.Get("controller-method/{user}", fooController{}.Show)
		r.Post("controller-invokable", fooController{}.Invoke)
		r.Domain("{account}.example.com").Group(func(r *routing.Router) {
			r.Get("user/{id}", func(*http.Ctx) error { return nil }).As("user.show").Middleware("web")
		})
	})
	app.Command("route:list -v").
		AssertSuccessful().
		ExpectsOutputToContain("closure").
		ExpectsOutputToContain(closureLine).
		ExpectsOutputToContain("controller-invokable").
		ExpectsOutputToContain("fooController.Show").
		ExpectsOutputToContain("user.show").
		// Go lists the web group's middleware rather than the group name.
		ExpectsOutputToContain("⇂ start-session").
		ExpectsOutputToContain("Showing [4] routes")
}

// Source: RouteListCommandTest::testRouteCanBeFilteredByName
func TestRouteListFiltersByName(t *stdtesting.T) {
	var closureLine string
	app := routeListApp(t, 200, func(r *routing.Router) {
		r.Get("/", noop)
		closureLine = here()
		r.Get("/foo", func(*http.Ctx) error { return nil }).As("foo.show")
	})
	app.Command("route:list --name=foo").
		AssertSuccessful().
		ExpectsOutputToContain("foo").
		ExpectsOutputToContain("foo.show").
		ExpectsOutputToContain(closureLine).
		ExpectsOutputToContain("Showing [1] routes")
}

// Source: RouteListCommandTest::testRouteCanBeFilteredByAction
func TestRouteListFiltersByAction(t *stdtesting.T) {
	app := routeListApp(t, 60, func(r *routing.Router) {
		r.Get("/", func(*http.Ctx) error { return nil })
		r.Get("foo/{user}", fooController{}.Show)
	})
	app.Command("route:list --action=fooController").
		AssertSuccessful().
		ExpectsOutput("").
		ExpectsOutput("  GET|HEAD       foo/{user} ... testing.fooController.Show").
		ExpectsOutput("").
		ExpectsOutput("                                        Showing [1] routes").
		ExpectsOutput("")
}

// Source: RouteListCommandTest::testClosurePathIsDisplayedInVerboseMode
func TestRouteListShowsClosurePathVerbose(t *stdtesting.T) {
	var closureLine string
	app := routeListApp(t, 70, func(r *routing.Router) {
		closureLine = here()
		r.Get("closure-path", func(*http.Ctx) error { return nil })
		r.Get("controller-method/{user}", fooController{}.Show)
	})
	app.Command("route:list -v").AssertSuccessful().ExpectsOutputToContain(closureLine)
}

// Source: RouteListCommandTest::testClosurePathIsDisplayedInNonVerboseMode
func TestRouteListShowsClosurePath(t *stdtesting.T) {
	var closureLine string
	app := routeListApp(t, 200, func(r *routing.Router) {
		closureLine = here()
		r.Get("closure-path", func(*http.Ctx) error { return nil })
	})
	app.Command("route:list").AssertSuccessful().ExpectsOutputToContain(closureLine)
}

// Source: RouteListCommandTest::testClosurePathIsIncludedInJsonOutput
func TestRouteListJSONIncludesClosurePath(t *stdtesting.T) {
	var closureLine string
	app := routeListApp(t, 70, func(r *routing.Router) {
		closureLine = here()
		r.Get("closure-path", func(*http.Ctx) error { return nil })
		r.Get("controller-method/{user}", fooController{}.Show)
	})
	app.Command("route:list --json").AssertSuccessful().ExpectsOutputToContain(`"path":"` + closureLine + `"`)
}

// Source: RouteListCommandTest::testControllerRouteHasNullPathInJsonOutput
func TestRouteListJSONControllerHasNullPath(t *stdtesting.T) {
	app := routeListApp(t, 70, func(r *routing.Router) {
		r.Get("controller-method/{user}", fooController{}.Show)
	})
	app.Command("route:list --json").AssertSuccessful().ExpectsOutputToContain(`"path":null`)
}

// Source: RouteListCommandTest::testDisplayRoutesExceptVendor. The
// framework's redirect routes are not vendor routes; Go has no view
// route helper, so that route is left out.
func TestRouteListExceptVendor(t *stdtesting.T) {
	app := routeListApp(t, 70, func(r *routing.Router) {
		r.Get("foo/{user}", fooController{}.Show)
		r.RedirectRoute("redirect", "destination")
	})
	app.Command("route:list -v --except-vendor").
		AssertSuccessful().
		ExpectsOutput("").
		ExpectsOutput("  GET|HEAD       foo/{user} ............. testing.fooController.Show").
		ExpectsOutput("  ANY            redirect ................................. Redirect").
		ExpectsOutput("").
		ExpectsOutput("                                                  Showing [2] routes").
		ExpectsOutput("")
	app.Command("route:list --only-vendor").AssertFailed()
}

// Source: RouteListCommandTest::testDisplayRoutesWithBindingFieldsAsJson.
// Go's encoder does not escape "/", so the URI is matched as it is.
func TestRouteListJSONShowsBindingFields(t *stdtesting.T) {
	app := routeListApp(t, 70, func(r *routing.Router) {
		r.Get("users/{user:name}/posts/{post:slug}", func(*http.Ctx) error { return nil })
	})
	app.Command("route:list --json").AssertSuccessful().ExpectsOutputToContain("users/{user:name}/posts/{post:slug}")
}
