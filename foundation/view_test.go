package foundation

import (
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/view"
)

type teapotPage struct{ Status int }

func init() {
	view.Register(view.Typed(view.Binding[teapotPage]{
		Name: "errors.418", // a status no other test of this package renders
		Func: func(w *katana.Writer, d teapotPage) error {
			w.Raw("<h1>Teapot ")
			katana.Escape(w, d.Status)
			w.Raw("</h1>")
			return nil
		},
		FromMap: func(m map[string]any) (teapotPage, error) {
			s, _ := m["status"].(int)
			return teapotPage{Status: s}, nil
		},
	}))
}

// The kernel renders error pages with the errors.* views when the app has
// them, and the built-in page for statuses without one.
func TestKernelErrorViews(t *testing.T) {
	app, _ := httpApp(t, func(r *routing.Router) {
		r.Get("/tea", func(c *http.Ctx) error { return errors.Abort(418) })
	})
	if w := do(app, "GET", "/tea"); w.Code != 418 || w.Body.String() != "<h1>Teapot 418</h1>" {
		t.Errorf("418 = %d %q", w.Code, w.Body.String())
	}
	if w := do(app, "GET", "/missing"); w.Code != 404 || w.Body.String() == "<h1>Teapot 418</h1>" {
		t.Errorf("404 = %d %q", w.Code, w.Body.String())
	}
}

type headersPage struct{}

func init() {
	view.Register(view.Typed(view.Binding[headersPage]{
		Name: "errors.431", // a status no other test of this package renders
		Func: func(w *katana.Writer, _ headersPage) error {
			w.Raw(`<a href="`)
			katana.Escape(w, katana.Route(w, "home"))
			w.Raw(`">Home</a>`)
			return nil
		},
		FromMap: func(map[string]any) (headersPage, error) { return headersPage{}, nil },
	}))
}

// An error of the global middleware, before any route matched (a body too
// large, maintenance), renders its page with route() working: the view
// uses the application's router.
func TestGlobalMiddlewareErrorPagesKnowTheRoutes(t *testing.T) {
	app, _ := webApp(t, map[string]string{"APP_KEY": testAppKey}, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "home") }).As("home")
	}, func(m *Middleware) {
		m.Append(func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				if c.R.URL.Path == "/huge-headers" {
					return errors.Abort(431)
				}
				return next(c)
			}
		})
	})
	if w := do(app, "GET", "/huge-headers"); w.Code != 431 || w.Body.String() != `<a href="http://example.com">Home</a>` {
		t.Errorf("431 = %d %q", w.Code, w.Body.String())
	}
}
