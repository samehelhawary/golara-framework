package foundation

import (
	"context"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
)

const testAppKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func webApp(t *testing.T, vars map[string]string, fn func(r *routing.Router), mw ...func(m *Middleware)) (*App, *recordingLogger) {
	t.Helper()
	rec := &recordingLogger{}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(lookupOf(vars)).
		WithRouting(fn).
		WithMiddleware(mw...).
		WithExceptions(func(h *errors.Handler) { h.SetLogger(rec) }))
	return app, rec
}

// client keeps cookies between requests, like a browser.
type client struct {
	t       *testing.T
	app     *App
	cookies map[string]string
}

func (cl *client) do(method, target string, body url.Values, headers ...string) *httptest.ResponseRecorder {
	cl.t.Helper()
	var r *stdhttp.Request
	if body != nil {
		r = httptest.NewRequest(method, target, strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	for k, v := range cl.cookies {
		r.AddCookie(&stdhttp.Cookie{Name: k, Value: v})
	}
	w := httptest.NewRecorder()
	cl.app.Handler().ServeHTTP(w, r)
	for _, ck := range w.Result().Cookies() {
		if ck.MaxAge < 0 {
			delete(cl.cookies, ck.Name)
			continue
		}
		cl.cookies[ck.Name] = ck.Value
	}
	return w
}

func TestWebGroupSessionAndCSRF(t *testing.T) {
	app, _ := webApp(t, map[string]string{"APP_KEY": testAppKey}, func(r *routing.Router) {
		r.Group(func(r *routing.Router) {
			r.Get("/form", func(c *http.Ctx) error {
				c.Session().Put("visits", "1")
				return c.String(200, middleware.CSRFToken(c))
			})
			r.Post("/submit", func(c *http.Ctx) error {
				v, _ := c.Session().Get("visits")
				return c.String(200, "ok:"+v.(string)+":"+c.InputString("name"))
			})
			r.Get("/flash", func(c *http.Ctx) error {
				return routing.Redirect(c).To("/show").With("status", "saved").WithErrors(map[string][]string{"name": {"Required."}}).Send()
			})
			r.Get("/show", func(c *http.Ctx) error {
				s, _ := c.Session().Get("status")
				msg, _ := s.(string)
				return c.String(200, msg+"|"+middleware.Errors(c).First("name"))
			})
		}, routing.Middleware("web"))
	})
	cl := &client{t: t, app: app, cookies: map[string]string{}}

	form := cl.do("GET", "/form", nil)
	if form.Code != 200 || len(form.Body.String()) != 40 {
		t.Fatalf("GET /form = %d %q", form.Code, form.Body.String())
	}
	token := form.Body.String()
	session, _ := url.QueryUnescape(cl.cookies["golara_session"])
	if session == "" || !crypt.AppearsEncrypted(session) {
		t.Fatalf("session cookie %q should be set and encrypted; cookies %v", session, cl.cookies)
	}
	if cl.cookies["XSRF-TOKEN"] == "" {
		t.Error("XSRF-TOKEN cookie missing")
	}

	if w := cl.do("POST", "/submit", url.Values{"name": {" Taylor "}}); w.Code != 419 {
		t.Errorf("POST without token = %d, want 419", w.Code)
	}
	if w := cl.do("POST", "/submit", url.Values{"name": {" Taylor "}, "_token": {token}}); w.Code != 200 || w.Body.String() != "ok:1:Taylor" {
		t.Errorf("POST with token = %d %q", w.Code, w.Body.String())
	}
	if w := cl.do("POST", "/submit", nil, "X-CSRF-TOKEN", token); w.Code != 200 {
		t.Errorf("POST with header token = %d", w.Code)
	}

	if w := cl.do("GET", "/flash", nil); w.Code != 302 {
		t.Fatalf("redirect = %d", w.Code)
	}
	if w := cl.do("GET", "/show", nil); w.Body.String() != "saved|Required." {
		t.Errorf("flashed data = %q", w.Body.String())
	}
	if w := cl.do("GET", "/show", nil); w.Body.String() != "|" {
		t.Errorf("flash data should last one request, got %q", w.Body.String())
	}
}

func TestWebGroupWithoutKey(t *testing.T) {
	app, rec := webApp(t, nil, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "home") }).Middleware("web")
		r.Get("/api", func(c *http.Ctx) error { return c.String(200, "api") }).Middleware("api")
	})
	if w := do(app, "GET", "/"); w.Code != 500 {
		t.Errorf("web route without app.key = %d, want 500", w.Code)
	}
	if len(rec.msgs) == 0 || !strings.Contains(rec.msgs[0], "No application encryption key") {
		t.Errorf("reported %v", rec.msgs)
	}
	if w := do(app, "GET", "/api"); w.Code != 200 {
		t.Errorf("api route without app.key = %d, want 200", w.Code)
	}
	if _, err := app.Encrypter(); !errors.Is(err, ErrMissingAppKey) {
		t.Errorf("Encrypter err = %v", err)
	}

	bad, _ := webApp(t, map[string]string{"APP_KEY": "base64:%%%"}, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "home") }).Middleware("web")
	})
	if w := do(bad, "GET", "/"); w.Code != 500 {
		t.Errorf("web route with a bad key = %d", w.Code)
	}
}

func TestGlobalMiddleware(t *testing.T) {
	app, _ := webApp(t, map[string]string{"APP_KEY": testAppKey}, func(r *routing.Router) {
		r.Post("/echo", func(c *http.Ctx) error {
			v := c.Input("blank")
			return c.String(200, c.InputString("name")+"|"+boolStr(v == nil))
		})
		r.Get("/api/ping", func(c *http.Ctx) error { return c.String(200, "pong") })
	}, func(m *Middleware) { m.MaxPostSize(64) })

	r := httptest.NewRequest("POST", "/echo", strings.NewReader("name=+Taylor+&blank="))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, r)
	if w.Body.String() != "Taylor|true" {
		t.Errorf("trim/convert = %q", w.Body.String())
	}

	big := httptest.NewRequest("POST", "/echo", strings.NewReader(strings.Repeat("x", 100)))
	w = httptest.NewRecorder()
	app.Handler().ServeHTTP(w, big)
	if w.Code != 413 {
		t.Errorf("oversized post = %d", w.Code)
	}

	cors := httptest.NewRequest("GET", "/api/ping", nil)
	cors.Header.Set("Origin", "https://example.com")
	w = httptest.NewRecorder()
	app.Handler().ServeHTTP(w, cors)
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("CORS headers = %v", w.Header())
	}

	if w := do(app, "GET", "/bad%FF"); w.Code != 400 {
		t.Errorf("malformed path = %d", w.Code)
	}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func TestMaintenanceAndThrottle(t *testing.T) {
	app, _ := webApp(t, nil, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "home") })
		r.Get("/health", func(c *http.Ctx) error { return c.String(200, "ok") })
		r.Get("/limited", func(c *http.Ctx) error { return c.String(200, "ok") }).Middleware("throttle:2,1")
	}, func(m *Middleware) { m.PreventRequestsDuringMaintenance("/health") })

	for i, want := range []int{200, 200, 429} {
		if w := do(app, "GET", "/limited"); w.Code != want {
			t.Errorf("request %d = %d, want %d", i+1, w.Code, want)
		}
	}

	down, _ := webApp(t, nil, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "home") })
		r.Get("/health", func(c *http.Ctx) error { return c.String(200, "ok") })
	}, func(m *Middleware) { m.PreventRequestsDuringMaintenance("/health") })
	if err := down.MaintenanceMode().Activate(context.Background(), maintenance.Payload{Status: 503}); err != nil {
		t.Fatal(err)
	}
	if w := do(down, "GET", "/"); w.Code != 503 {
		t.Errorf("down = %d", w.Code)
	}
	if w := do(down, "GET", "/health"); w.Code != 200 {
		t.Errorf("excepted path while down = %d", w.Code)
	}
}

func TestSignedRoutesAndURLs(t *testing.T) {
	app, _ := webApp(t, map[string]string{"APP_KEY": testAppKey, "APP_URL": "https://golara.test"}, func(r *routing.Router) {
		r.Get("/invite/{id}", func(c *http.Ctx) error { return c.String(200, "invited "+c.Param("id")) }).
			As("invite").Middleware("signed")
	})
	u := app.URL().For(nil)
	plain, err := u.Route("invite", 7)
	if err != nil || plain != "https://golara.test/invite/7" {
		t.Fatalf("Route = %q, %v", plain, err)
	}
	signed, err := u.SignedRoute("invite", 7)
	if err != nil {
		t.Fatal(err)
	}
	if w := do(app, "GET", signed); w.Code != 200 || w.Body.String() != "invited 7" {
		t.Errorf("signed = %d %q", w.Code, w.Body.String())
	}
	if w := do(app, "GET", strings.Replace(signed, "/7?", "/8?", 1)); w.Code != 403 {
		t.Errorf("tampered = %d", w.Code)
	}
	if w := do(app, "GET", plain); w.Code != 403 {
		t.Errorf("unsigned = %d", w.Code)
	}
}

func TestMiddlewareConfigurator(t *testing.T) {
	var order []string
	mark := func(name string) http.Middleware {
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error { order = append(order, name); return next(c) }
		}
	}
	app, _ := webApp(t, map[string]string{"APP_KEY": testAppKey}, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "ok") }).Middleware("api", "custom")
	}, func(m *Middleware) {
		m.Prepend(mark("first")).Append(mark("last")).
			API([]any{mark("api-after")}, mark("api-before")).
			Alias("custom", routing.Simple(mark("custom"))).
			TrustProxies("*").TrustHosts(false).
			EncryptCookies("plain").ValidateCSRFTokens("webhooks/*").TrimStrings("raw").
			CORS(middleware.CORSOptions{}).
			PreventRequestForgery(func(cfg *middleware.CSRFConfig) { cfg.AllowSameSite = true }).
			ThrottleAPI().Priority(routing.DefaultPriority...)
		m.WebAppend()
	})
	app.RateLimiter().For("api", nil)
	w := do(app, "GET", "http://localhost/")
	if w.Code != 200 && w.Code != 500 {
		t.Fatalf("status = %d", w.Code)
	}
	if strings.Join(order, ",") == "" || order[0] != "first" || order[1] != "last" {
		t.Errorf("global order = %v", order)
	}
	if app.Sessions() == nil || app.RateLimiter() == nil {
		t.Error("services missing")
	}
	if w := do(app, "GET", "http://evil.test/"); w.Code != 404 {
		t.Errorf("untrusted host = %d, want 404 (Bad hostname provided.)", w.Code)
	}
	local, _ := webApp(t, map[string]string{"APP_ENV": "local"}, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, "ok") })
	}, func(m *Middleware) { m.TrustHosts(true) })
	if w := do(local, "GET", "http://evil.test/"); w.Code != 200 {
		t.Errorf("hosts are not checked locally, got %d", w.Code)
	}
}

func TestMiddlewareGroupAppendPrepend(t *testing.T) {
	m := newMiddleware()
	m.WebAppend("a1", "a2").WebPrepend("p1").APIAppend("x").APIPrepend("y", "z")
	m.Web([]any{"a3"}, "p2") // deprecated form still adds to both ends
	if got := fmt.Sprint(m.groupAppend["web"], m.groupPrepend["web"]); got != "[a1 a2 a3] [p1 p2]" {
		t.Errorf("web = %s", got)
	}
	if got := fmt.Sprint(m.groupAppend["api"], m.groupPrepend["api"]); got != "[x] [y z]" {
		t.Errorf("api = %s", got)
	}
}
