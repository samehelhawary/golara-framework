package foundation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
)

// authUser is a Strata user model for the "strata" provider path.
type authUser struct {
	strata.Model
	ID            int64
	Email         string
	Password      string
	RememberToken *string
	APIToken      *string
}

func init() {
	strata.Register(&strata.Meta[*authUser]{
		Name: "AuthUser", Table: "users", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "email", "password", "remember_token", "api_token"},
		Ptr: func(m *authUser, i int) any {
			return []any{&m.ID, &m.Email, &m.Password, &m.RememberToken, &m.APIToken}[i]
		},
		Value: func(m *authUser, i int) any {
			return []any{m.ID, m.Email, m.Password, m.RememberToken, m.APIToken}[i]
		},
		Model: func(m *authUser) *strata.Model { return &m.Model },
	})
}

func authRoutes(r *routing.Router) {
	r.Group(func(r *routing.Router) {
		r.Get("/login", func(c *http.Ctx) error { return c.String(200, "login form") }).As("login").Middleware("guest")
		r.Post("/login", func(c *http.Ctx) error {
			ok, err := auth.Attempt(c, auth.Credentials{"email": c.InputString("email"), "password": c.InputString("password")}, c.Boolean("remember"))
			if err != nil {
				return err
			}
			if !ok {
				return c.String(422, "bad credentials")
			}
			return routing.Redirect(c).Intended("/dashboard").Send()
		})
		r.Get("/dashboard", func(c *http.Ctx) error {
			return c.String(200, fmt.Sprintf("hello %v", auth.ID(c)))
		}).As("dashboard").Middleware("auth")
		r.Get("/session", func(c *http.Ctx) error { return c.String(200, "ok") }).Middleware("auth", "auth.session")
		r.Get("/confirm-password", func(c *http.Ctx) error {
			middleware.MarkPasswordConfirmed(c)
			return c.String(200, "confirmed")
		}).As("password.confirm")
		r.Get("/settings", func(c *http.Ctx) error { return c.String(200, "settings") }).Middleware("auth", "password.confirm")
		r.Get("/verified", func(c *http.Ctx) error { return c.String(200, "verified area") }).Middleware("auth", "verified")
		r.Get("/admin", func(c *http.Ctx) error { return c.String(200, "admin") }).Middleware("auth", "can:see-admin")
		r.Post("/logout", func(c *http.Ctx) error {
			g, err := auth.Stateful(c)
			if err != nil {
				return err
			}
			if err := g.Logout(); err != nil {
				return err
			}
			return c.String(200, "bye")
		}).Middleware("auth")
	}, routing.Middleware("web"))
	r.Get("/basic", func(c *http.Ctx) error { return c.String(200, "basic ok") }).Middleware("web", "auth.basic")
	r.Get("/api/me", func(c *http.Ctx) error {
		return c.JSON(200, map[string]any{"id": auth.ID(c, "api")})
	}).Middleware("auth:api")
}

// authApp boots an application with a users table on SQLite; provider is
// "database" or "strata".
func authApp(t *testing.T, provider string, sessionDriver ...string) (*App, string) {
	t.Helper()
	driver := "file"
	if len(sessionDriver) > 0 {
		driver = sessionDriver[0]
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "db.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app := mustCreate(t, Configure(UseBasePath(dir)).
		WithEnvLookup(lookupOf(map[string]string{"APP_ENV": "testing", "APP_KEY": testAppKey, "BCRYPT_ROUNDS": "4"})).
		WithConfig(func(r *config.Repository) error {
			users := map[string]any{"driver": "database", "table": "users"}
			if provider == "strata" {
				users = map[string]any{"driver": "strata", "model": "AuthUser"}
			}
			return r.SetMany(map[string]any{
				"database.connections.sqlite": map[string]any{"driver": "sqlite", "database": filepath.Join(dir, "db.sqlite")},
				"auth.providers":              map[string]any{"users": users},
				"auth.guards": map[string]any{
					"web": map[string]any{"driver": "session", "provider": "users"},
					"api": map[string]any{"driver": "token", "provider": "users", "hash": true},
				},
				"auth.timebox_duration": 0,
				"session.driver":        driver,
			})
		}).
		WithRouting(authRoutes))
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })
	if provider == "strata" {
		AuthModel[*authUser](app, "AuthUser")
	}
	app.Gate().Define("see-admin", gate.Func(func(_ context.Context, u auth.Authenticatable) gate.Response {
		return gate.When(fmt.Sprint(u.AuthIdentifier()) == "1")
	}))
	ctx := context.Background()
	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.For(conn).Create(ctx, "users", func(b *schema.Blueprint) {
		b.ID()
		b.String("email")
		b.String("password")
		b.RememberToken()
		b.String("api_token").Nullable()
	}); err != nil {
		t.Fatal(err)
	}
	hashed, err := app.Hash().Make("secret")
	if err != nil {
		t.Fatal(err)
	}
	err = query.Table(conn, "users").Insert(ctx, map[string]any{
		"email": "taylor@example.com", "password": hashed, "remember_token": nil,
		"api_token": fmt.Sprintf("%x", sha256.Sum256([]byte("api-secret"))),
	})
	if err != nil {
		t.Fatal(err)
	}
	return app, hashed
}

func TestAuthKernel(t *testing.T) {
	for _, provider := range []string{"database", "strata"} {
		t.Run(provider, func(t *testing.T) { authKernelScenario(t, provider) })
	}
}

func authKernelScenario(t *testing.T, provider string) {
	app, _ := authApp(t, provider)
	if app.Auth() == nil || app.Passwords() == nil {
		t.Fatal("auth services missing")
	}
	browser := &client{t: t, app: app, cookies: map[string]string{}}

	// A guest is sent to the login route, and the URL is remembered.
	w := browser.do("GET", "/dashboard", nil)
	if w.Code != 302 || !strings.HasSuffix(w.Header().Get("Location"), "/login") {
		t.Fatalf("guest dashboard = %d %s", w.Code, w.Header().Get("Location"))
	}
	// JSON requests get a 401.
	w = browser.do("GET", "/dashboard", nil, "Accept", "application/json")
	if w.Code != 401 || !strings.Contains(w.Body.String(), "Unauthenticated.") {
		t.Fatalf("json guest = %d %s", w.Code, w.Body.String())
	}
	if w = browser.do("POST", "/login", url.Values{"email": {"taylor@example.com"}, "password": {"wrong"}}); w.Code != 422 {
		t.Fatalf("bad login = %d", w.Code)
	}
	w = browser.do("POST", "/login", url.Values{"email": {"taylor@example.com"}, "password": {"secret"}, "remember": {"1"}})
	if w.Code != 302 || !strings.HasSuffix(w.Header().Get("Location"), "/dashboard") {
		t.Fatalf("login = %d %s", w.Code, w.Header().Get("Location"))
	}
	recaller := auth.RecallerNameFor("web")
	if browser.cookies[recaller] == "" {
		t.Fatal("no remember cookie")
	}
	if w = browser.do("GET", "/dashboard", nil); w.Code != 200 || w.Body.String() != "hello 1" {
		t.Fatalf("dashboard = %d %s", w.Code, w.Body.String())
	}
	// guest pages redirect signed-in users to the dashboard route.
	if w = browser.do("GET", "/login", nil); w.Code != 302 || !strings.HasSuffix(w.Header().Get("Location"), "/dashboard") {
		t.Fatalf("guest page when signed in = %d %s", w.Code, w.Header().Get("Location"))
	}
	// The gate sees the authenticated user.
	if w = browser.do("GET", "/admin", nil); w.Code != 200 {
		t.Fatalf("can route = %d %s", w.Code, w.Body.String())
	}
	if !app.Auth().CheckFrom(context.Background(), "") == false {
		t.Error("CheckFrom outside a request")
	}
	if w = browser.do("GET", "/session", nil); w.Code != 200 {
		t.Fatalf("auth.session = %d", w.Code)
	}
	// GenericUser and the Strata wrapper do not implement MustVerifyEmail.
	if w = browser.do("GET", "/verified", nil); w.Code != 200 {
		t.Fatalf("verified = %d", w.Code)
	}
	// The password was never confirmed in this session.
	if w = browser.do("GET", "/settings", nil); w.Code != 302 || !strings.HasSuffix(w.Header().Get("Location"), "/confirm-password") {
		t.Fatalf("settings = %d %s", w.Code, w.Header().Get("Location"))
	}
	if w = browser.do("GET", "/settings", nil, "Accept", "application/json"); w.Code != 423 {
		t.Fatalf("settings json = %d", w.Code)
	}
	browser.do("GET", "/confirm-password", nil)
	if w = browser.do("GET", "/settings", nil); w.Code != 200 {
		t.Fatalf("settings after confirm = %d", w.Code)
	}

	// A new session with only the remember cookie signs back in.
	remembered := &client{t: t, app: app, cookies: map[string]string{recaller: browser.cookies[recaller]}}
	if w = remembered.do("GET", "/dashboard", nil); w.Code != 200 || w.Body.String() != "hello 1" {
		t.Fatalf("remembered = %d %s", w.Code, w.Body.String())
	}

	// A password change ends sessions guarded by auth.session (which
	// records the password hash on first use, as in the source).
	if w = remembered.do("GET", "/session", nil); w.Code != 200 {
		t.Fatalf("auth.session = %d", w.Code)
	}
	conn, _ := app.DB().Connection()
	newHash, _ := app.Hash().Make("changed")
	if _, err := query.Table(conn, "users").Where("id", 1).Update(context.Background(), map[string]any{"password": newHash}); err != nil {
		t.Fatal(err)
	}
	if w = remembered.do("GET", "/session", nil); w.Code != 302 {
		t.Fatalf("auth.session after password change = %d", w.Code)
	}
	if w = remembered.do("GET", "/dashboard", nil); w.Code != 302 {
		t.Fatalf("signed out session still authenticated = %d", w.Code)
	}

	// HTTP Basic.
	basic := func(user, pass string) int {
		r := httptest.NewRequest("GET", "/basic", nil)
		r.SetBasicAuth(user, pass)
		rw := httptest.NewRecorder()
		app.Handler().ServeHTTP(rw, r)
		return rw.Code
	}
	if code := basic("taylor@example.com", "nope"); code != 401 {
		t.Errorf("basic bad = %d", code)
	}
	if code := basic("taylor@example.com", "changed"); code != 200 {
		t.Errorf("basic = %d", code)
	}

	// Token guard with hashed tokens.
	api := func(token string) (int, map[string]any) {
		r := httptest.NewRequest("GET", "/api/me", nil)
		r.Header.Set("Accept", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		rw := httptest.NewRecorder()
		app.Handler().ServeHTTP(rw, r)
		var out map[string]any
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		return rw.Code, out
	}
	if code, _ := api(""); code != 401 {
		t.Errorf("api without token = %d", code)
	}
	if code, body := api("api-secret"); code != 200 || body["id"] != float64(1) {
		t.Errorf("api = %d %v", code, body)
	}
	if code, _ := api("wrong"); code != 401 {
		t.Errorf("api with a wrong token = %d", code)
	}

	// Logout.
	if w = browser.do("POST", "/logout", nil); w.Code != 302 && w.Code != 200 {
		t.Fatalf("logout = %d", w.Code)
	}
}

func TestAuthClearResetsCommand(t *testing.T) {
	app, _ := authApp(t, "database")
	conn, _ := app.DB().Connection()
	ctx := context.Background()
	if err := schema.For(conn).Create(ctx, "password_reset_tokens", func(b *schema.Blueprint) {
		b.String("email").Primary()
		b.String("token")
		b.Timestamp("created_at").Nullable()
	}); err != nil {
		t.Fatal(err)
	}
	_ = query.Table(conn, "password_reset_tokens").Insert(ctx, map[string]any{"email": "old@example.com", "token": "x", "created_at": "2000-01-01 00:00:00"})
	out, code := runCommand(t, app, "auth:clear-resets")
	if code != 0 || !strings.Contains(out, "Expired password reset tokens cleared successfully.") {
		t.Fatalf("auth:clear-resets = %d %s", code, out)
	}
	if n, _ := query.Table(conn, "password_reset_tokens").Count(ctx); n != 0 {
		t.Errorf("tokens left = %d", n)
	}
	if out, code := runCommand(t, app, "auth:clear-resets", "missing"); code == 0 || !strings.Contains(out, "Password resetter [missing] is not defined.") {
		t.Errorf("missing broker = %d %s", code, out)
	}
}

func TestAuthMiddlewareRedirects(t *testing.T) {
	app, rec := webApp(t, map[string]string{"APP_KEY": testAppKey, "APP_ENV": "testing"}, func(r *routing.Router) {
		r.Get("/home", func(c *http.Ctx) error { return c.String(200, "home") }).Middleware("web", "auth")
		r.Get("/guest", func(c *http.Ctx) error { return c.String(200, "guest") }).Middleware("web", "guest")
	}, func(m *Middleware) {
		m.RedirectTo(func(*http.Ctx) string { return "/signin" }, func(*http.Ctx) string { return "/app" })
	})
	AuthModel[*authUser](app, "User")
	t.Cleanup(func() { auth.RedirectGuestsUsing(nil) })
	cl := &client{t: t, app: app, cookies: map[string]string{}}
	if w := cl.do("GET", "/home", nil); w.Code != 302 || w.Header().Get("Location") != "http://example.com/signin" && !strings.HasSuffix(w.Header().Get("Location"), "/signin") {
		t.Fatalf("redirect guests = %d %s %v", w.Code, w.Header().Get("Location"), rec.msgs)
	}
	if w := cl.do("GET", "/guest", nil); w.Code != 200 {
		t.Fatalf("guest = %d", w.Code)
	}
	if got := sameSite("strict"); got != stdhttp.SameSiteStrictMode || sameSite("none") != stdhttp.SameSiteNoneMode || sameSite("") != stdhttp.SameSiteDefaultMode {
		t.Error("sameSite")
	}
}
