package apitokens_test

import (
	stdhttptest "net/http/httptest"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/contrib/apitokens"
	"github.com/samehelhawary/golara-framework/http"
	htest "github.com/samehelhawary/golara-framework/http/httptest"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

func TestIssueAndUseToken(t *stdtesting.T) {
	app := newApp(t)
	app.PostJSON("/tokens", map[string]any{"email": "taylor@example.com", "password": "wrong", "device_name": "x"}).AssertStatus(422)
	app.PostJSON("/tokens", map[string]any{"email": "nobody@example.com", "password": "secret", "device_name": "x"}).AssertStatus(422)
	res := app.PostJSON("/tokens", map[string]any{"email": "taylor@example.com", "password": "secret", "device_name": "iphone"}).AssertCreated()
	plain, _ := res.JSON("token").(string)

	app.GetJSON("/api/user", bearer(plain)).AssertOk().
		AssertJSONPath("id", 1).AssertJSONPath("token", "iphone").AssertJSONPath("can_read", true)
	app.GetJSON("/api/user").AssertUnauthorized()
	app.GetJSON("/api/user", bearer(plain+"x")).AssertUnauthorized()

	// Logging out revokes the token the request was made with.
	app.DeleteJSON("/api/token", nil, bearer(plain)).AssertOk().AssertJSONPath("revoked", true)
	app.GetJSON("/api/user", bearer(plain)).AssertUnauthorized()
}

func TestTokenOfDeletedUser(t *stdtesting.T) {
	app := newApp(t)
	nt, _ := apitokens.CreateToken(app.Context(), auth.NewGenericUser(map[string]any{"id": int64(99)}), "ghost", nil, apitokens.CreateOptions{})
	app.GetJSON("/api/user", bearer(nt.PlainText)).AssertUnauthorized()
}

func TestAbilitiesMiddleware(t *stdtesting.T) {
	app := newApp(t)
	ctx := app.Context()
	u := user(t, app, 1)
	read, _ := apitokens.CreateToken(ctx, u, "read", []string{"posts:read"}, apitokens.CreateOptions{})
	both, _ := apitokens.CreateToken(ctx, u, "both", []string{"posts:read", "posts:write"}, apitokens.CreateOptions{})
	all, _ := apitokens.CreateToken(ctx, u, "all", []string{"*"}, apitokens.CreateOptions{})
	none, _ := apitokens.CreateToken(ctx, u, "none", []string{}, apitokens.CreateOptions{})

	tests := []struct {
		name, uri, token string
		status           int
	}{
		{"all abilities: one missing", "/api/all", read.PlainText, 403},
		{"all abilities: both", "/api/all", both.PlainText, 200},
		{"all abilities: wildcard", "/api/all", all.PlainText, 200},
		{"any ability: one", "/api/any", read.PlainText, 200},
		{"any ability: none", "/api/any", none.PlainText, 403},
		{"guest", "/api/all", "", 401},
		{"no auth middleware: default guard has no user", "/api/abilities-only", read.PlainText, 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *stdtesting.T) {
			var h map[string]string
			if tt.token != "" {
				h = bearer(tt.token)
			}
			res := app.GetJSON(tt.uri, h).AssertStatus(tt.status)
			if tt.status == 403 {
				res.AssertJSONPath("message", "Invalid ability provided.")
			}
		})
	}
	err := &apitokens.MissingAbilityError{}
	err.ShouldntReport()
}

func TestActingAs(t *stdtesting.T) {
	app := newApp(t)
	u := user(t, app, 2)
	app.WithContext(apitokens.ActingAs(u, "posts:read"))
	app.GetJSON("/api/user").AssertOk().AssertJSONPath("id", 2).AssertJSONPath("token", "testing").AssertJSONPath("can_read", true)
	app.GetJSON("/api/any").AssertOk()
	app.GetJSON("/api/all").AssertForbidden()
	// No stored token to revoke.
	app.DeleteJSON("/api/token", nil).AssertOk().AssertJSONPath("revoked", false)

	other := newApp(t)
	other.WithContext(apitokens.ActingAs(user(t, other, 1), "*"))
	other.GetJSON("/api/all").AssertOk()
}

func TestStatefulSessionRequests(t *stdtesting.T) {
	app := newApp(t, gtest.Config("apitokens.stateful", "spa.test,*.example.com"))
	u := user(t, app, 1)
	// gtest's ActingAs signs the user in on the session guard.
	app.ActingAs(u, "web")
	app.GetJSON("/spa/user", map[string]string{"Referer": "https://spa.test/dashboard"}).AssertOk().
		AssertJSONPath("token", "transient").AssertJSONPath("can_read", true)
	app.GetJSON("/spa/user", map[string]string{"Origin": "https://app.example.com"}).AssertOk()
	// Not a first-party domain, or no session: the token is needed.
	app.GetJSON("/spa/user", map[string]string{"Referer": "https://evil.test/"}).AssertUnauthorized()
	app.GetJSON("/spa/user").AssertUnauthorized()
	app.GetJSON("/api/user", map[string]string{"Referer": "https://spa.test/"}).AssertUnauthorized()
	app.GetJSON("/spa/user", map[string]string{"Referer": "::bad"}).AssertUnauthorized()
}

func TestStatefulGuest(t *stdtesting.T) {
	app := newApp(t, gtest.Config("apitokens.stateful", "spa.test"))
	nt, _ := apitokens.CreateToken(app.Context(), user(t, app, 2), "t", nil, apitokens.CreateOptions{})
	// No session user: the bearer token still authenticates.
	h := bearer(nt.PlainText)
	h["Referer"] = "https://spa.test/"
	app.GetJSON("/spa/user", h).AssertOk().AssertJSONPath("id", 2)
}

func TestGuardMethods(t *stdtesting.T) {
	app := newApp(t)
	u := user(t, app, 1)
	nt, _ := apitokens.CreateToken(app.Context(), u, "t", []string{"a"}, apitokens.CreateOptions{})
	p, _ := app.Auth().CreateUserProvider("users")
	m := apitokens.Default()

	g := apitokens.NewGuard("tokens", p, nil, m, apitokens.GuardOptions{})
	if g.Name() != "tokens" || g.Check() || !g.Guest() || g.ID() != nil || g.HasUser() || g.Token() != nil || g.Provider() != p {
		t.Error("guard without a request")
	}
	if _, err := g.Authenticate(); err == nil {
		t.Error("Authenticate a guest")
	}
	if ok, err := g.Validate(auth.Credentials{"token": ""}); ok || err != nil {
		t.Error("Validate an empty token")
	}
	req := stdhttptest.NewRequestWithContext(app.Context(), "GET", "/", nil)
	c := htest.NewCtx(t, stdhttptest.NewRecorder(), req)
	rg := apitokens.NewGuard("tokens", p, c, m, apitokens.GuardOptions{})
	for creds, want := range map[string]bool{nt.PlainText: true, "1|nope": false} {
		if ok, err := rg.Validate(auth.Credentials{"token": creds}); err != nil || ok != want {
			t.Errorf("Validate(%q) = %v, %v", creds, ok, err)
		}
	}
	if err := g.SetUser(u); err != nil || !g.Check() || g.ID() == nil || !g.HasUser() {
		t.Error("SetUser")
	}
	if got, err := g.Authenticate(); err != nil || got != u {
		t.Error("Authenticate")
	}
	g.ForgetUser()
	g.SetProvider(nil)
	if g.HasUser() || g.Provider() != nil {
		t.Error("ForgetUser, SetProvider")
	}
	if ok, _ := g.Validate(auth.Credentials{"token": nt.PlainText}); ok {
		t.Error("Validate without a provider")
	}
	if _, ok := apitokens.CurrentToken(nil); ok {
		t.Error("CurrentToken(nil)")
	}
}

func TestEnsureFrontendRequestsAreStateful(t *stdtesting.T) {
	app := newApp(t, gtest.Config("apitokens.stateful", "spa.test"))
	u := user(t, app, 1)
	app.ActingAs(u, "web")
	spa := map[string]string{"Referer": "https://spa.test/dashboard"}
	// A first-party request runs with the session, without the web group.
	res := app.GetJSON("/stateful/user", spa).AssertOk().AssertJSONPath("token", "transient").AssertJSONPath("id", 1)
	if res.Header().Get("Set-Cookie") == "" {
		t.Error("the first-party response sets no session cookie")
	}
	// Another program's request has no session: it needs its token, and
	// gets no cookie.
	res = app.GetJSON("/stateful/user").AssertUnauthorized()
	if c := res.Header().Get("Set-Cookie"); c != "" {
		t.Errorf("a request without a first-party origin got a cookie: %q", c)
	}
	nt, _ := apitokens.CreateToken(app.Context(), user(t, app, 2), "cli", nil, apitokens.CreateOptions{})
	app.GetJSON("/stateful/user", bearer(nt.PlainText)).AssertOk().AssertJSONPath("id", 2).AssertJSONPath("token", "cli")
}

func TestEnsureFrontendRequestsAreStatefulUnknownAlias(t *stdtesting.T) {
	r := routing.New()
	mw := apitokens.EnsureFrontendRequestsAreStateful(apitokens.New(nil, apitokens.Config{Stateful: []string{"spa.test"}}), r)
	r.Get("/x", func(c *http.Ctx) error { return c.String(200, "ok") }).Middleware(mw)
	w := stdhttptest.NewRecorder()
	req := stdhttptest.NewRequest("GET", "/x", nil)
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Errorf("a request from elsewhere = %d", w.Code)
	}
	w = stdhttptest.NewRecorder()
	req = stdhttptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Origin", "https://spa.test")
	r.ServeHTTP(w, req)
	if w.Code != 500 {
		t.Errorf("without the session aliases = %d, want 500", w.Code)
	}
}
