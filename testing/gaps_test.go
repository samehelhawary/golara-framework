package testing

import (
	"fmt"
	"sync"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/view"
)

type typedPage struct{ Title string }

func typedPageView(w *katana.Writer, d typedPage) error {
	katana.Escape(w, d.Title)
	return w.Err()
}

var registerTypedView = sync.OnceFunc(func() {
	view.Register(view.Typed(view.Binding[typedPage]{Name: "testing.typed", Func: typedPageView}))
})

func gapRoutes(r *routing.Router) {
	r.Get("/typed", func(c *http.Ctx) error {
		return http.RenderView(c, 200, typedPageView, typedPage{Title: "Hi"})
	})
	r.Get("/fail", func(*http.Ctx) error { return fmt.Errorf("disk full") })
	r.Post("/invalid", func(c *http.Ctx) error {
		return routing.Redirect(c).Back().WithErrors(map[string][]string{"name": {"The name field is required."}}).Send()
	}).Middleware("web")
	r.Get("/whoami", func(c *http.Ctx) error {
		v, _ := c.Session().Get("user")
		return c.String(200, fmt.Sprint(v))
	}).Middleware("web")
	r.Get("/plain", func(c *http.Ctx) error { return c.String(200, "plain") })
}

func gapApp(t *stdtesting.T) *App {
	t.Helper()
	registerTypedView()
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(gapRoutes)
	}, Config("app.key", testKey), Config("session.driver", "array"))
}

func TestTypedViewsAreNamed(t *stdtesting.T) {
	app := gapApp(t)
	app.Get("/typed").AssertOk().AssertViewIs("testing.typed").AssertViewHas("Title", "Hi")
}

func TestStatusFailuresExplainTheRequest(t *stdtesting.T) {
	app := gapApp(t)
	f := record(t)
	app.t = f

	r := app.Get("/fail")
	if r.Err() == nil || r.Err().Error() != "disk full" {
		t.Errorf("Err = %v", r.Err())
	}
	f.expectFail(t, "The following error occurred during the last request:\n\ndisk full", func() { r.AssertOk() })
	f.expectFail(t, "The name field is required.", func() { app.From("/form").Post("/invalid", nil).AssertOk() })
	f.expectFail(t, "The following errors occurred during the last request", func() {
		fakeResponse(f, app, 422, `{"message":"x","errors":{"email":["bad"]}}`).AssertOk()
	})
	if app.Get("/plain").Err() != nil {
		t.Errorf("a successful request has no error")
	}
}

func TestWithSessionWritesTheStore(t *stdtesting.T) {
	app := gapApp(t)
	// No request has started a session yet, and /plain never does.
	app.WithSession(map[string]any{"user": "taylor"})
	if app.SessionData()["user"] != "taylor" {
		t.Errorf("SessionData = %v", app.SessionData())
	}
	app.Get("/plain").AssertOk()
	app.Get("/whoami").AssertContent("taylor").AssertSessionHas("user", "taylor")
	app.WithSession(map[string]any{"user": "abigail"})
	app.Get("/whoami").AssertContent("abigail")
	app.FlushSession()
	app.Get("/whoami").AssertContent("<nil>")
}
