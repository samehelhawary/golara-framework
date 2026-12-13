package foundation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

func debugPageApp(t *testing.T, debug, redact bool) *App {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "db.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app := mustCreate(t, Configure(UseBasePath(dir)).
		WithEnvLookup(lookupOf(map[string]string{"APP_ENV": "local", "APP_KEY": testAppKey})).
		WithConfig(func(r *config.Repository) error {
			return r.SetMany(map[string]any{
				"app.debug":                   debug,
				"app.name":                    "Debug Shop",
				"app.editor":                  "vscode",
				"database.connections.sqlite": map[string]any{"driver": "sqlite", "database": filepath.Join(dir, "db.sqlite"), "redact_bindings": redact},
				"auth.providers":              map[string]any{"users": map[string]any{"driver": "database", "table": "users"}},
				"auth.guards":                 map[string]any{"web": map[string]any{"driver": "session", "provider": "users"}},
				"session.driver":              "array",
			})
		}).
		WithRouting(func(r *routing.Router) {
			r.Get("/orders/{order}", func(c *http.Ctx) error {
				conn := database.Conn()
				conn.EnableQueryLog()
				if _, err := conn.Scalar(c, "select 40 + ?", 2); err != nil {
					return err
				}
				g, err := auth.GuardFor(c)
				if err != nil {
					return err
				}
				if err := g.SetUser(auth.NewGenericUser(map[string]any{"id": 77})); err != nil {
					return err
				}
				panic("order <failed>")
			}).As("orders.show")
		}))
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })
	return app
}

func TestDebugPageWiring(t *testing.T) {
	app := debugPageApp(t, true, false)
	w := do(app, "GET", "/orders/5?api_key=abc")
	body := w.Body.String()
	if w.Code != 500 {
		t.Fatalf("status = %d", w.Code)
	}
	for _, want := range []string{
		"panic: order &lt;failed&gt;", "Debug Shop", "env: local", "framework " + FrameworkVersion(),
		`href="vscode://file/`, "orders.show", "/orders/{order}", "Route parameter order",
		`<td class="k">Authenticated user</td><td>77</td>`,
		"select 40 &#43; ?", "[2]", "sqlite · ",
		"api_key=redacted",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("debug page missing %q", want)
		}
	}
}

func TestDebugPageOffInProduction(t *testing.T) {
	app := debugPageApp(t, false, false)
	w := do(app, "GET", "/orders/5")
	body := w.Body.String()
	if w.Code != 500 || !strings.Contains(body, "Server Error") {
		t.Fatalf("status = %d body %q", w.Code, body)
	}
	for _, leak := range []string{"order &lt;", "Debug Shop", "select 40", "vscode", "Stack"} {
		if strings.Contains(body, leak) {
			t.Errorf("production error page leaks %q", leak)
		}
	}
}

func TestDebugPageRedactsBindings(t *testing.T) {
	app := debugPageApp(t, true, true)
	body := do(app, "GET", "/orders/5").Body.String()
	if !strings.Contains(body, "select 40 &#43; ?") || strings.Contains(body, `<span class="note">[2]</span>`) {
		t.Error("redact_bindings should hide the bindings and keep the SQL")
	}
}
