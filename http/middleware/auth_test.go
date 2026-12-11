package middleware_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/session"
)

type mwHasher struct{}

func (mwHasher) Make(p string) (string, error) { return "h:" + p, nil }
func (mwHasher) Check(p, h string) bool        { return h == "h:"+p }
func (mwHasher) NeedsRehash(string) bool       { return false }

type mwUser struct {
	verified bool
	password string
}

func (u *mwUser) AuthIdentifierName() string                { return "id" }
func (u *mwUser) AuthIdentifier() any                       { return int64(1) }
func (u *mwUser) AuthPasswordName() string                  { return "password" }
func (u *mwUser) AuthPassword() string                      { return u.password }
func (u *mwUser) RememberToken() string                     { return "" }
func (u *mwUser) SetRememberToken(string)                   {}
func (u *mwUser) RememberTokenName() string                 { return "" }
func (u *mwUser) HasVerifiedEmail() bool                    { return u.verified }
func (u *mwUser) MarkEmailAsVerified(context.Context) error { return nil }
func (u *mwUser) EmailForVerification() string              { return "a@example.com" }

// mwAuth builds a router whose "web" guard is a request guard: the X-User
// header ("verified" or "unverified") picks the user.
func mwAuth(t *testing.T, routes func(r *routing.Router, m *auth.Manager)) *routing.Router {
	t.Helper()
	cfg := auth.DefaultConfig()
	cfg.Guards = map[string]map[string]any{
		"web":     {"driver": "header"},
		"session": {"driver": "session"},
	}
	cfg.Providers = nil
	m := auth.NewManager(cfg, auth.WithHasher(func() (auth.Hasher, error) { return mwHasher{}, nil }))
	m.ViaRequest("header", func(c *http.Ctx, _ auth.UserProvider) (auth.Authenticatable, error) {
		switch c.Header("X-User") {
		case "verified":
			return &mwUser{verified: true, password: "h:pw"}, nil
		case "unverified":
			return &mwUser{password: "h:pw"}, nil
		}
		return nil, nil
	})
	r := routing.New()
	sess := session.NewManager(session.Config{Driver: "array", Cookie: "s", Path: "/", Lifetime: 120}, nil)
	r.AliasMiddleware("start-session", routing.Simple(middleware.StartSession(sess)))
	r.AliasMiddleware("auth", middleware.Authenticate(m, func(*http.Ctx) string { return "/signin" }))
	r.AliasMiddleware("auth.basic", middleware.AuthenticateWithBasicAuth(m))
	r.AliasMiddleware("auth.session", routing.Simple(middleware.AuthenticateSession(m, nil)))
	r.AliasMiddleware("guest", middleware.RedirectIfAuthenticated(m, r, nil))
	r.AliasMiddleware("verified", middleware.EnsureEmailIsVerified(m))
	r.AliasMiddleware("password.confirm", middleware.RequirePassword(time.Hour))
	routes(r, m)
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
	return r
}

func serve(r *routing.Router, target string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func ok(c *http.Ctx) error { return c.String(200, "ok") }

func TestAuthMiddlewareUnit(t *testing.T) {
	r := mwAuth(t, func(r *routing.Router, m *auth.Manager) {
		r.Get("/home", ok).Middleware("start-session", "auth")
		r.Get("/multi", func(c *http.Ctx) error { return c.String(200, m.DefaultGuard(c)) }).Middleware("start-session", "auth:session,web")
		r.Get("/missing", ok).Middleware("auth:nope")
		r.Get("/guest", ok).Middleware("start-session", "guest")
		r.Get("/dashboard", ok)
		r.Get("/verified", ok).Middleware("start-session", "verified")
		r.Get("/verify-notice", ok).As("verification.notice")
		r.Get("/confirm", ok).Middleware("start-session", "password.confirm:confirm.page,5")
		r.Get("/confirm-page", func(c *http.Ctx) error {
			middleware.MarkPasswordConfirmed(c)
			return c.String(200, "confirmed")
		}).As("confirm.page")
		r.Get("/basic", ok).Middleware("auth.basic")
		r.Get("/basic-session", ok).Middleware("start-session", "auth.basic:session,name")
		r.Get("/session", ok).Middleware("start-session", "auth.session")
	})

	if w := serve(r, "/home"); w.Code != 401 && w.Code != 302 {
		t.Errorf("guest home = %d", w.Code)
	}
	if w := serve(r, "/home", "X-User", "verified"); w.Code != 200 {
		t.Errorf("home = %d", w.Code)
	}
	if w := serve(r, "/multi", "X-User", "verified"); w.Body.String() != "web" {
		t.Errorf("ShouldUse = %q", w.Body.String())
	}
	if w := serve(r, "/missing"); w.Code != 500 {
		t.Errorf("undefined guard = %d", w.Code)
	}
	if w := serve(r, "/guest", "X-User", "verified"); w.Code != 302 || !strings.HasSuffix(w.Header().Get("Location"), "/dashboard") {
		t.Errorf("guest = %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := serve(r, "/guest"); w.Code != 200 {
		t.Errorf("guest as guest = %d", w.Code)
	}
	if w := serve(r, "/verified", "X-User", "verified"); w.Code != 200 {
		t.Errorf("verified = %d", w.Code)
	}
	if w := serve(r, "/verified", "X-User", "unverified"); w.Code != 302 || !strings.HasSuffix(w.Header().Get("Location"), "/verify-notice") {
		t.Errorf("unverified = %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := serve(r, "/verified", "Accept", "application/json"); w.Code != 403 {
		t.Errorf("unverified json = %d", w.Code)
	}
	if w := serve(r, "/confirm"); w.Code != 302 || !strings.HasSuffix(w.Header().Get("Location"), "/confirm-page") {
		t.Errorf("confirm = %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := serve(r, "/confirm", "Accept", "application/json"); w.Code != 423 {
		t.Errorf("confirm json = %d", w.Code)
	}
	if w := serve(r, "/basic"); w.Code != 500 {
		t.Errorf("basic on a request guard = %d", w.Code)
	}
	if w := serve(r, "/basic-session"); w.Code != 401 || w.Header().Get("WWW-Authenticate") != "Basic" {
		t.Errorf("basic without credentials = %d", w.Code)
	}
	if w := serve(r, "/session"); w.Code != 200 {
		t.Errorf("auth.session as guest = %d", w.Code)
	}
	if w := serve(r, "/session", "X-User", "verified"); w.Code != 200 {
		t.Errorf("auth.session = %d", w.Code)
	}
}
