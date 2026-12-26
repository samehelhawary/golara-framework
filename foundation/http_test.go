package foundation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type recordingLogger struct{ msgs []string }

func (l *recordingLogger) LogAttrs(_ context.Context, _ slog.Level, msg string, _ ...slog.Attr) {
	l.msgs = append(l.msgs, msg)
}

func httpApp(t *testing.T, fn func(r *routing.Router)) (*App, *recordingLogger) {
	t.Helper()
	rec := &recordingLogger{}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithRouting(fn).
		WithExceptions(func(h *errors.Handler) { h.SetLogger(rec) }))
	return app, rec
}

func do(app *App, method, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, httptest.NewRequest(method, target, nil))
	return w
}

func TestKernelRoutesRequests(t *testing.T) {
	app, rec := httpApp(t, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "home") }).As("home")
		r.Get("/posts/{post}", func(c *http.Ctx) error { return c.String(200, "post "+c.Param("post")) })
		r.Get("/missing", func(*http.Ctx) error { return errors.HTTP(404, "No such thing") })
		r.Get("/boom", func(*http.Ctx) error { return errors.New("database down") })
		r.Get("/panic", func(*http.Ctx) error { panic("kaboom") })
	})

	tests := []struct {
		target   string
		status   int
		body     string
		reported bool
	}{
		{"/", 200, "home", false},
		{"/posts/42", 200, "post 42", false},
		{"/missing", 404, "Not Found", false}, // HTTP errors are not reported; the 404 page shows the status text
		{"/boom", 500, "Server Error", true},  // internal details never leak
		{"/panic", 500, "Server Error", true}, // panics are recovered and reported
		{"/nowhere", 404, "Not Found", false},
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			before := len(rec.msgs)
			w := do(app, "GET", tt.target)
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.body) {
				t.Errorf("got %d %q, want %d containing %q", w.Code, w.Body.String(), tt.status, tt.body)
			}
			if reported := len(rec.msgs) > before; reported != tt.reported {
				t.Errorf("reported = %v, want %v (log: %v)", reported, tt.reported, rec.msgs)
			}
		})
	}
}

func TestKernelJSONErrors(t *testing.T) {
	app, _ := httpApp(t, func(r *routing.Router) {
		r.Get("/api/thing", func(*http.Ctx) error { return errors.HTTP(422, "Invalid thing") })
	})
	req := httptest.NewRequest("GET", "/api/thing", nil)
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, req)
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 422 || body["message"] != "Invalid thing" {
		t.Errorf("got %d %q", w.Code, w.Body.String())
	}
}

func TestRouterBoundAndRoutesFromProviders(t *testing.T) {
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithProviders(ProviderFunc(func(_ context.Context, a *App) error { return nil })).
		Booted(func(a *App) error { return nil }).
		WithRouting(func(r *routing.Router) {
			r.Get("/a", func(c *http.Ctx) error { return c.String(200, "a") })
		}))
	if app.Router() == nil || len(app.Router().Routes()) == 0 {
		t.Fatal("router not set up")
	}
}

func TestInvalidRoutesFailCreate(t *testing.T) {
	_, err := Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithRouting(func(r *routing.Router) {
			h := func(c *http.Ctx) error { return nil }
			r.Get("/a", h).As("dup")
			r.Get("/b", h).As("dup")
		}).Create()
	if err == nil || !strings.Contains(err.Error(), "routes") {
		t.Fatalf("err = %v, want a routes error", err)
	}
}

func TestServeGracefulShutdown(t *testing.T) {
	started := make(chan struct{})
	app, _ := httpApp(t, func(r *routing.Router) {
		r.Get("/slow", func(c *http.Ctx) error {
			close(started)
			time.Sleep(100 * time.Millisecond)
			return c.String(200, "done")
		})
	})
	terminated := false
	app.Terminating(func(context.Context) error { terminated = true; return nil })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- app.Serve(ctx, ServeOptions{Listener: ln, ShutdownTimeout: 2 * time.Second}) }()

	// Start a slow request, then stop the server while it is in flight.
	got := make(chan string, 1)
	go func() {
		resp, err := stdhttp.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			got <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		got <- string(b)
	}()
	// Stop only once the request is in the handler: a connection the
	// server has accepted but not yet read is idle, and shutdown closes it.
	<-started
	cancel()

	if body := <-got; body != "done" {
		t.Errorf("in-flight request got %q, want it to finish", body)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve: %v", err)
	}
	if !terminated {
		t.Error("terminating callbacks did not run")
	}
}

func TestServeListenError(t *testing.T) {
	app, _ := httpApp(t, func(*routing.Router) {})
	err := app.Serve(context.Background(), ServeOptions{Addr: "256.0.0.1:bad"})
	if err == nil || !strings.Contains(err.Error(), "serve") {
		t.Errorf("err = %v, want a serve error", err)
	}
}

func routeListApp(t *testing.T) *App {
	h := func(c *http.Ctx) error { return nil }
	app, _ := httpApp(t, func(r *routing.Router) {
		r.AliasMiddleware("auth", func([]string) http.Middleware { return func(n http.Handler) http.Handler { return n } })
		r.Get("/", h).As("home")
		r.Post("/posts", h).As("posts.store").Middleware("auth")
		r.Get("/posts/{post}", h).As("posts.show")
		r.Delete("/admin/users/{user}", h)
		r.Any("/any", h)
	})
	return app
}

func runCommand(t *testing.T, app *App, args ...string) (string, int) {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLUMNS", "80")
	var out bytes.Buffer
	code := app.RunWith(context.Background(), args, strings.NewReader(""), &out, &out)
	return out.String(), code
}

func TestRouteListCLI(t *testing.T) {
	// Source: RouteListCommandTest (format of forCli)
	out, code := runCommand(t, routeListApp(t), "route:list")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for _, want := range []string{
		"GET|HEAD", "posts/{post}", "posts.show", "DELETE", "admin/users/{user}", "ANY",
		// The served local disk's storage.local routes are listed too, as
		// in the source.
		"storage/{path}", "Showing [7] routes",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if w := len([]rune(line)); w > 80 {
			t.Errorf("line wider than the terminal (%d): %q", w, line)
		}
	}

	verbose, _ := runCommand(t, routeListApp(t), "route:list", "-v")
	if !strings.Contains(verbose, "⇂ auth") {
		t.Errorf("-v should list middleware:\n%s", verbose)
	}
}

func TestRouteListFiltersAndJSON(t *testing.T) {
	app := routeListApp(t)
	tests := []struct {
		args []string
		want int
	}{
		{[]string{"--method=post"}, 2}, // the ANY route matches too, as in the source
		{[]string{"--name=posts"}, 2},
		{[]string{"--path=admin"}, 1},
		{[]string{"--except-path=posts,admin"}, 4}, // with the two storage routes
		{[]string{"--method=delete", "--path=admin"}, 2 - 1},
	}
	for _, tt := range tests {
		args := append([]string{"route:list", "--json"}, tt.args...)
		out, code := runCommand(t, app, args...)
		var rows []map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rows); err != nil || code != 0 {
			t.Fatalf("%v: exit %d, %v: %s", tt.args, code, err, out)
		}
		if len(rows) != tt.want {
			t.Errorf("%v: %d rows, want %d: %s", tt.args, len(rows), tt.want, out)
		}
	}

	out, _ := runCommand(t, app, "route:list", "--json", "--name=posts.show")
	if !strings.Contains(out, `"uri":"/posts/{post}"`) || !strings.Contains(out, `"domain":null`) {
		t.Errorf("JSON shape: %s", out)
	}
	// The definition is where the route was registered: routeListApp.
	if !strings.Contains(out, `http_test.go:179"`) {
		t.Errorf("definition: %s", out)
	}

	out, code := runCommand(t, app, "route:list", "--name=nothing")
	if code != 1 || !strings.Contains(out, "doesn't have any routes") {
		t.Errorf("empty result: exit %d %q", code, out)
	}
	out, _ = runCommand(t, app, "route:list", "--json", "--name=nothing")
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("empty JSON = %q", out)
	}

	sorted, _ := runCommand(t, app, "route:list", "--json", "--sort=name", "-r")
	if !strings.HasPrefix(strings.TrimSpace(sorted), `[{"domain":null,"method":"PUT","uri":"/storage/{path}"`) {
		t.Errorf("reverse name sort: %s", sorted)
	}
}

// BenchmarkHelloWorldKernel measures the full kernel path for a
// middleware-free route: Ctx pooling, routing and a string response.
func BenchmarkHelloWorldKernel(b *testing.B) {
	b.ReportAllocs()
	app := mustCreate(b, Configure(UseBasePath(b.TempDir())).WithEnvLookup(noEnv).
		WithRouting(func(r *routing.Router) {
			r.Get("/", func(c *http.Ctx) error { return c.String(200, "Hello, World!") })
		}))
	h := app.Handler()
	req := httptest.NewRequest("GET", "/", nil)
	w := &discardWriter{h: stdhttp.Header{}}
	for b.Loop() {
		clear(w.h)
		h.ServeHTTP(w, req)
	}
}

type discardWriter struct{ h stdhttp.Header }

func (d *discardWriter) Header() stdhttp.Header            { return d.h }
func (d *discardWriter) Write(p []byte) (int, error)       { return len(p), nil }
func (d *discardWriter) WriteHeader(int)                   {}
func (d *discardWriter) WriteString(s string) (int, error) { return len(s), nil }

func TestKernelDebugRendering(t *testing.T) {
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(lookupOf(map[string]string{"APP_DEBUG": "true"})).
		WithRouting(func(r *routing.Router) {
			r.Get("/boom", func(*http.Ctx) error { return errors.New("database down") })
		}).
		WithExceptions(func(h *errors.Handler) {
			h.SetLogger(&recordingLogger{})
			http.ShouldRenderJSONWhen(h, func(c *http.Ctx, _ error) bool { return c.Query("json") != "" })
		}))
	if w := do(app, "GET", "/boom"); w.Code != 500 || !strings.Contains(w.Body.String(), "database down") {
		t.Errorf("debug page = %d %q", w.Code, w.Body.String())
	}
	if w := do(app, "GET", "/boom?json=1"); !strings.Contains(w.Body.String(), `"exception"`) {
		t.Errorf("debug JSON = %q", w.Body.String())
	}
}

// WrapHandler middleware run outside the kernel, the first one outermost,
// and see the responses the kernel renders for errors.
func TestWrapHandler(t *testing.T) {
	app, _ := httpApp(t, func(r *routing.Router) {
		r.Get("/missing", func(*http.Ctx) error { return errors.HTTP(404, "No such thing") })
	})
	var trail []string
	built := 0
	for _, name := range []string{"outer", "inner"} {
		app.WrapHandler(func(next stdhttp.Handler) stdhttp.Handler {
			built++
			return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
				trail = append(trail, name)
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				trail = append(trail, fmt.Sprintf("%s saw %d", name, rec.Code))
				w.WriteHeader(rec.Code)
			})
		})
	}
	if w := do(app, "GET", "/missing"); w.Code != 404 {
		t.Errorf("status %d", w.Code)
	}
	if got := strings.Join(trail, ", "); got != "outer, inner, inner saw 404, outer saw 404" {
		t.Errorf("trail: %s", got)
	}
	do(app, "GET", "/missing")
	if built != 2 {
		t.Errorf("the middleware were built %d times, want once each", built)
	}
}
