package auth_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
)

func TestConfigFromRepository(t *testing.T) {
	c := auth.ConfigFromRepository(config.New(map[string]any{
		"app": map[string]any{"key": "k"},
		"auth": map[string]any{
			"defaults":         map[string]any{"guard": "api", "passwords": "admins"},
			"guards":           map[string]any{"api": map[string]any{"driver": "token", "provider": "users"}},
			"password_timeout": 60,
			"timebox_duration": 1000,
			"verification":     map[string]any{"expire": 5},
		},
		"hashing": map[string]any{"rehash_on_login": false},
	}))
	if c.DefaultGuard != "api" || c.DefaultPasswords != "admins" || c.HashKey != "k" {
		t.Errorf("defaults = %+v", c)
	}
	if _, ok := c.Guards["web"]; ok || c.Guards["api"]["driver"] != "token" {
		t.Errorf("guards = %v", c.Guards)
	}
	if c.Providers["users"]["driver"] != "strata" {
		t.Errorf("providers = %v", c.Providers)
	}
	if c.PasswordTimeout != time.Minute || c.Timebox != time.Millisecond || c.VerificationExpire != 5*time.Minute || c.RehashOnLogin {
		t.Errorf("durations = %+v", c)
	}
	def := auth.ConfigFromRepository(config.New(nil))
	if def.DefaultGuard != "web" || def.Timebox != auth.DefaultTimebox || !def.RehashOnLogin || def.PasswordTimeout != 3*time.Hour {
		t.Errorf("default config = %+v", def)
	}
}

// Source: tests/Auth/AuthManagerTest and AuthTokenGuardTest.
func TestManagerGuards(t *testing.T) {
	p := newProvider()
	m := newManager(p, events.New())
	r := newRequest(t, "GET", "/", "")

	g1, err := m.Guard(r.c)
	if err != nil || g1.Name() != "web" {
		t.Fatal(g1, err)
	}
	if g2, _ := m.Guard(r.c, "web"); g2 != g1 {
		t.Error("guard not cached per request")
	}
	if !m.HasResolvedGuards(r.c) {
		t.Error("HasResolvedGuards")
	}
	other := newRequest(t, "GET", "/", "")
	if g3, _ := m.Guard(other.c); g3 == g1 {
		t.Error("guard shared between requests")
	}
	if _, err := m.Guard(r.c, "missing"); err == nil || err.Error() != "Auth guard [missing] is not defined." {
		t.Errorf("missing guard = %v", err)
	}
	m.ShouldUse(r.c, "api")
	if m.DefaultGuard(r.c) != "api" || m.DefaultGuard(other.c) != "web" {
		t.Error("ShouldUse leaked across requests")
	}
	if g, _ := m.Guard(r.c); g.Name() != "api" {
		t.Error("default guard after ShouldUse")
	}
	m.ForgetGuards(r.c)
	if m.HasResolvedGuards(r.c) {
		t.Error("ForgetGuards")
	}
	if g, err := m.Guard(nil); err != nil || g.Check() {
		t.Errorf("guard without request = %v, %v", g, err)
	}
}

func TestManagerDriversAndProviders(t *testing.T) {
	cfg := auth.DefaultConfig()
	cfg.Guards["odd"] = map[string]any{"driver": "nope"}
	cfg.Guards["custom"] = map[string]any{"driver": "header", "provider": "users"}
	cfg.Providers["bad"] = map[string]any{"driver": "nope"}
	cfg.Providers["db"] = map[string]any{"driver": "database"}
	m := auth.NewManager(cfg)
	r := newRequest(t, "GET", "/", "")
	if _, err := m.Guard(r.c, "odd"); err == nil || err.Error() != "Auth driver [nope] for guard [odd] is not defined." {
		t.Errorf("odd driver = %v", err)
	}
	// The default users provider names a Strata model that is not registered.
	if _, err := m.Guard(r.c); err == nil || !strings.Contains(err.Error(), "user model [User] is not registered") {
		t.Errorf("unregistered model = %v", err)
	}
	if _, err := m.CreateUserProvider("bad"); err == nil || err.Error() != "Authentication user provider [nope] is not defined." {
		t.Errorf("bad provider = %v", err)
	}
	if _, err := m.CreateUserProvider("db"); err == nil {
		t.Error("database provider without a database")
	}
	if p, err := m.CreateUserProvider("missing"); p != nil || err != nil {
		t.Errorf("missing provider = %v, %v", p, err)
	}
	if _, err := m.Hasher(); err == nil {
		t.Error("Hasher without one configured")
	}

	mem := newProvider()
	m.Model("User", func(auth.Hasher) auth.UserProvider { return mem })
	if _, err := m.Guard(r.c); err == nil {
		t.Error("model provider without a hasher")
	}
	m2 := auth.NewManager(cfg, auth.WithHasher(func() (auth.Hasher, error) { return plainHasher{}, nil }))
	m2.Model("User", func(h auth.Hasher) auth.UserProvider { return mem })
	if p, err := m2.CreateUserProvider("users"); p != mem || err != nil {
		t.Errorf("model provider = %v, %v", p, err)
	}

	m2.ViaRequest("header", func(c *http.Ctx, p auth.UserProvider) (auth.Authenticatable, error) {
		if c.Header("X-User") == "1" {
			return p.RetrieveByID(c, 1)
		}
		return nil, nil
	})
	g, err := m2.Guard(r.c, "custom")
	if err != nil || g.Check() || g.ID() != nil {
		t.Fatalf("request guard = %v, %v", g, err)
	}
	r2 := newRequest(t, "GET", "/", "")
	r2.c.R.Header.Set("X-User", "1")
	if ok, _ := g.Validate(auth.Credentials{"request": r2.c}); !ok {
		t.Error("request guard Validate")
	}
	if ok, _ := g.Validate(auth.Credentials{}); ok {
		t.Error("request guard Validate without a request")
	}
	g2, _ := m2.Guard(r2.c, "custom")
	if g2.ID() != int64(1) || g2.Guest() {
		t.Error("request guard user")
	}
	if u, err := g2.Authenticate(); u == nil || err != nil {
		t.Error("request guard Authenticate")
	}
	_ = g2.SetUser(mem.users[1])
	if g2.ID() != int64(2) || g2.Provider() != mem {
		t.Error("request guard SetUser")
	}
	g2.SetProvider(nil)
}

func TestTokenGuard(t *testing.T) {
	p := newProvider()
	p.users[0].Token = "plain-token"
	m := newManager(p, events.New())
	cases := map[string]func(r *request){
		"query":  func(r *request) { r.c.R.URL.RawQuery = "api_token=plain-token" },
		"bearer": func(r *request) { r.c.R.Header.Set("Authorization", "Bearer plain-token") },
		"basic":  func(r *request) { r.c.R.SetBasicAuth("", "plain-token") },
	}
	for name, set := range cases {
		r := newRequest(t, "GET", "/", "")
		set(r)
		g, err := m.Guard(r.c, "api")
		if err != nil {
			t.Fatal(err)
		}
		if g.ID() != int64(1) {
			t.Errorf("%s: id = %v", name, g.ID())
		}
	}
	r := newRequest(t, "GET", "/", "")
	g, _ := m.Guard(r.c, "api")
	if g.Check() {
		t.Error("token guard without a token")
	}
	if ok, _ := g.Validate(auth.Credentials{"api_token": "plain-token"}); !ok {
		t.Error("Validate")
	}
	if ok, _ := g.Validate(auth.Credentials{"api_token": ""}); ok {
		t.Error("Validate empty")
	}
	if _, err := g.Authenticate(); err == nil {
		t.Error("Authenticate without token")
	}
	_ = g.SetUser(p.users[1])
	if !g.Check() {
		t.Error("SetUser")
	}

	// With hash, the stored value is sha256(token).
	p.users[0].Token = "c76f8eb0d1ccfc37b7bfe9e2c41d1a92d2da2dd77ff4ee4b8b8be0a6d3c3bd0a"
	hashed := auth.NewTokenGuard("api", p, nil, auth.TokenGuardOptions{Hash: true})
	if ok, _ := hashed.Validate(auth.Credentials{"api_token": "nope"}); ok {
		t.Error("hashed Validate with a wrong token")
	}
}

func TestUserFromDerivedContext(t *testing.T) {
	p := newProvider()
	m := newManager(p, events.New())
	r := newRequest(t, "GET", "/", "")
	if err := m.ActingAs(r.c, p.users[0], "web"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(r.c, time.Minute)
	defer cancel()
	u, err := m.UserFrom(ctx)
	if err != nil || u != p.users[0] {
		t.Errorf("UserFrom(derived) = %v, %v", u, err)
	}
	if u, _ := m.UserFrom(context.Background()); u != nil {
		t.Error("UserFrom outside a request")
	}
	other := newRequest(t, "GET", "/", "")
	if u, _ := m.UserFrom(other.c); u != nil {
		t.Error("UserFrom fresh request")
	}
	if u, _ := m.UserFrom(nil); u != nil { //nolint:staticcheck // nil context on purpose
		t.Error("UserFrom(nil)")
	}
}

func TestFacade(t *testing.T) {
	prev := auth.Default()
	t.Cleanup(func() { auth.SetDefault(prev) })
	auth.SetDefault(nil)
	r := newRequest(t, "GET", "/", "")
	if _, err := auth.User(r.c); err != auth.ErrNoManager { //nolint:errorlint // sentinel
		t.Errorf("User without manager = %v", err)
	}
	if auth.Check(r.c) || auth.ID(r.c) != nil {
		t.Error("Check without manager")
	}
	if u, err := auth.CurrentUser(r.c); u != nil || err != nil {
		t.Error("CurrentUser without manager")
	}

	p := newProvider()
	auth.SetDefault(newManager(p, events.New()))
	if ok, err := auth.Attempt(r.c, auth.Credentials{"email": "taylor@example.com", "password": "secret"}, false); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if !auth.Check(r.c) || auth.ID(r.c) != int64(1) {
		t.Error("facade check")
	}
	if u, ok := auth.UserAs[*user](r.c); !ok || u.ID != 1 {
		t.Error("UserAs")
	}
	if _, ok := auth.UserAs[*auth.GenericUser](r.c); ok {
		t.Error("UserAs wrong type")
	}
	if u, _ := auth.CurrentUser(r.c); u == nil {
		t.Error("CurrentUser")
	}
	if _, err := auth.Stateful(r.c, "api"); err == nil {
		t.Error("token guard is not stateful")
	}
	g, _ := auth.Stateful(r.c)
	if err := g.Logout(); err != nil || auth.Check(r.c) {
		t.Error("logout")
	}
}
