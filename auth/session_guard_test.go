package auth_test

import (
	stdhttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support"
)

func sessionGuard(t *testing.T, m *auth.Manager, r *request) *auth.SessionGuard {
	t.Helper()
	g, err := m.Guard(r.c)
	if err != nil {
		t.Fatal(err)
	}
	return g.(*auth.SessionGuard)
}

// The key formulas match the source's 'login_'.$name.'_'.sha1(SessionGuard::class)
// (sha1 computed with PHP).
func TestSessionGuardKeyNames(t *testing.T) {
	const h = "59ba36addc2b2f9401580f014c7f58ea4e30989d"
	if got := auth.SessionKeyFor("web"); got != "login_web_"+h {
		t.Errorf("session key = %s", got)
	}
	if got := auth.RecallerNameFor("web"); got != "remember_web_"+h {
		t.Errorf("recaller name = %s", got)
	}
}

// hash_hmac('sha256', ...) values computed with PHP.
func TestHashPasswordForCookieMatchesPHP(t *testing.T) {
	got := auth.HashPasswordForCookie("base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "$2y$04$abcdefghijklmnopqrstuu")
	if got != "05aea0f8bd4f7c3a0a21bd1f015e6a24e4fb6f3471fc9a2b3bfb13c11e222d9c" {
		t.Errorf("hmac = %s", got)
	}
	if got := auth.HashPasswordForCookie("", "pw-hash"); got != "e3dad8aac638cf8574d637d6e5dd1465cbd493a14747013dcee96f72ee72e998" {
		t.Errorf("default-key hmac = %s", got)
	}
}

// Source: tests/Auth/AuthGuardTest testAttemptCallsRetrieveByCredentials,
// testLoginStoresIdentifierInSession, testLoginFiresLoginAndAuthenticatedEvents.
func TestAttemptLogsIn(t *testing.T) {
	p := newProvider()
	d := events.New()
	rec := record(d)
	m := newManager(p, d)
	r := newRequest(t, "POST", "/login", "")
	before := r.st.ID()
	g := sessionGuard(t, m, r)

	ok, err := g.Attempt(auth.Credentials{"email": "taylor@example.com", "password": "secret"}, false)
	if err != nil || !ok {
		t.Fatalf("Attempt = %v, %v", ok, err)
	}
	if rec.String() != "Attempting,Validated,Login(false),Authenticated" {
		t.Errorf("events = %s", rec)
	}
	if id, _ := r.st.Get(g.SessionKey()); id != int64(1) {
		t.Errorf("session id = %v", id)
	}
	if r.st.ID() == before {
		t.Error("session was not regenerated")
	}
	if h, _ := r.st.Get("password_hash_web"); h != auth.HashPasswordForCookie(m.Config().HashKey, "hashed:secret") {
		t.Errorf("password hash = %v", h)
	}
	if !g.Check() || g.ID() != int64(1) || g.Guest() {
		t.Error("guard is not authenticated")
	}
	if cookieNamed(r.w, g.RecallerName()) != nil {
		t.Error("recaller cookie sent without remember")
	}
}

func TestAttemptFailsAndTimeboxes(t *testing.T) {
	sleeps := support.FakeSleep(t)
	p := newProvider()
	d := events.New()
	rec := record(d)
	cfg := auth.DefaultConfig()
	cfg.Providers = map[string]map[string]any{"users": {"driver": "mem"}}
	m := auth.NewManager(cfg, auth.WithEvents(d))
	m.Provider("mem", func(map[string]any) (auth.UserProvider, error) { return p, nil })
	r := newRequest(t, "POST", "/login", "")
	g := sessionGuard(t, m, r)

	ok, err := g.Attempt(auth.Credentials{"email": "taylor@example.com", "password": "wrong"}, true)
	if err != nil || ok {
		t.Fatalf("Attempt = %v, %v", ok, err)
	}
	if rec.String() != "Attempting,Failed" {
		t.Errorf("events = %s", rec)
	}
	if g.LastAttempted() == nil {
		t.Error("last attempted user not kept")
	}
	if s := sleeps.Slept(); len(s) != 1 || s[0] <= 0 || s[0] > auth.DefaultTimebox {
		t.Errorf("timebox sleeps = %v", s)
	}
	if g.Check() {
		t.Error("guard authenticated after a failed attempt")
	}
	// A successful attempt returns early.
	if ok, _ := g.Attempt(auth.Credentials{"email": "taylor@example.com", "password": "secret"}, false); !ok {
		t.Fatal("attempt failed")
	}
	if len(sleeps.Slept()) != 1 {
		t.Errorf("successful attempt slept: %v", sleeps.Slept())
	}
	// Unknown user.
	if ok, _ := g.Validate(auth.Credentials{"email": "nobody@example.com", "password": "x"}); ok {
		t.Error("validated unknown user")
	}
}

func TestAttemptWhenAndRehash(t *testing.T) {
	p := newProvider()
	p.hasher = plainHasher{outdated: true}
	m := newManager(p, events.New())
	r := newRequest(t, "POST", "/login", "")
	g := sessionGuard(t, m, r)
	creds := auth.Credentials{"email": "taylor@example.com", "password": "secret"}
	no := func(auth.Authenticatable, *auth.SessionGuard) bool { return false }
	if ok, err := g.AttemptWhen(creds, []func(auth.Authenticatable, *auth.SessionGuard) bool{no}, false); ok || err != nil {
		t.Fatalf("AttemptWhen with a failing callback = %v, %v", ok, err)
	}
	yes := func(auth.Authenticatable, *auth.SessionGuard) bool { return true }
	if ok, err := g.AttemptWhen(creds, []func(auth.Authenticatable, *auth.SessionGuard) bool{yes}, false); !ok || err != nil {
		t.Fatalf("AttemptWhen = %v, %v", ok, err)
	}
	if p.rehash != 1 {
		t.Errorf("rehashes = %d, want 1 (rehash_on_login)", p.rehash)
	}
}

// Source: testLoginMethodQueuesCookieWhenRemembering, testUserUsesRememberCookieIfItExists.
func TestRememberMe(t *testing.T) {
	p := newProvider()
	d := events.New()
	m := newManager(p, d, auth.WithCookieOptions(auth.CookieOptions{Path: "/", Secure: true, SameSite: stdhttp.SameSiteLaxMode}))
	r := newRequest(t, "POST", "/login", "")
	g := sessionGuard(t, m, r)
	ok, err := g.Attempt(auth.Credentials{"email": "taylor@example.com", "password": "secret"}, true)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	u := p.users[0]
	if len(u.Token) != 60 || p.tokens != 1 {
		t.Fatalf("remember token = %q (updates %d)", u.Token, p.tokens)
	}
	ck := cookieNamed(r.w, g.RecallerName())
	if ck == nil {
		t.Fatal("no recaller cookie")
	}
	want := "1|" + u.Token + "|" + g.HashPasswordForCookie("hashed:secret")
	if ck.Value != want || !ck.HttpOnly || !ck.Secure || ck.MaxAge != int((576000*time.Minute).Seconds()) {
		t.Errorf("cookie = %+v", ck)
	}

	// A new session with only the cookie signs the user back in.
	rec := record(d)
	r2 := newRequest(t, "GET", "/", "", &stdhttp.Cookie{Name: g.RecallerName(), Value: ck.Value})
	g2 := sessionGuard(t, m, r2)
	got, err := g2.User()
	if err != nil || got != u {
		t.Fatalf("User via remember = %v, %v", got, err)
	}
	if !g2.ViaRemember() || rec.String() != "Login(true)" {
		t.Errorf("viaRemember = %v, events = %s", g2.ViaRemember(), rec)
	}
	if id, _ := r2.st.Get(g2.SessionKey()); id != int64(1) {
		t.Errorf("session id = %v", id)
	}

	// A cookie whose password hash is stale is refused; so is a bad token.
	for _, v := range []string{"1|" + u.Token + "|stale", "1|bad-token|" + g.HashPasswordForCookie("hashed:secret"), "garbage", "|x|y"} {
		r3 := newRequest(t, "GET", "/", "", &stdhttp.Cookie{Name: g.RecallerName(), Value: v})
		if got, _ := sessionGuard(t, m, r3).User(); got != nil {
			t.Errorf("cookie %q authenticated %v", v, got)
		}
	}
	// The legacy form holding the raw password hash is accepted.
	r4 := newRequest(t, "GET", "/", "", &stdhttp.Cookie{Name: g.RecallerName(), Value: "1|" + u.Token + "|hashed:secret"})
	if got, _ := sessionGuard(t, m, r4).User(); got != u {
		t.Error("raw password hash recaller refused")
	}
}

func TestUserFromSessionAfterRoundTrip(t *testing.T) {
	p := newProvider()
	m := newManager(p, events.New())
	r := newRequest(t, "POST", "/login", "")
	if _, err := sessionGuard(t, m, r).LoginUsingID(2, false); err != nil {
		t.Fatal(err)
	}
	id := r.save(t)

	// The next request reads the identifier back from JSON (a float64).
	r2 := newRequest(t, "GET", "/", id)
	g := sessionGuard(t, m, r2)
	u, err := g.User()
	if err != nil || u == nil || u.AuthIdentifier() != int64(2) {
		t.Fatalf("User = %v, %v", u, err)
	}
	lookups := p.lookups
	_, _ = g.User()
	g.Check()
	if p.lookups != lookups {
		t.Error("user resolved more than once per request")
	}
	if missing, _ := sessionGuard(t, m, r2).LoginUsingID(99, false); missing != nil {
		t.Error("LoginUsingID found a missing user")
	}
}

// Source: testLogoutRemovesSessionTokenAndRememberMeCookie,
// testLogoutDoesNotSetRememberTokenIfNotPreviouslySet.
func TestLogout(t *testing.T) {
	p := newProvider()
	d := events.New()
	m := newManager(p, d)
	r := newRequest(t, "POST", "/login", "")
	g := sessionGuard(t, m, r)
	if _, err := g.LoginUsingID(2, true); err != nil {
		t.Fatal(err)
	}
	if cookieNamed(r.w, g.RecallerName()) == nil {
		t.Fatal("no recaller cookie")
	}
	rec := record(d)
	if err := g.Logout(); err != nil {
		t.Fatal(err)
	}
	// The cookie queued in this request is taken back.
	if cookieNamed(r.w, g.RecallerName()) != nil {
		t.Error("recaller cookie still queued after logout")
	}
	if r.st.Has(g.SessionKey()) || g.Check() || g.ID() != nil {
		t.Error("still signed in")
	}
	if p.users[1].Token == "existing-token" {
		t.Error("remember token not cycled")
	}
	if rec.String() != "Logout" {
		t.Errorf("events = %s", rec)
	}

	// A request that came with the cookie expires it.
	r2 := newRequest(t, "GET", "/", "", &stdhttp.Cookie{Name: g.RecallerName(), Value: "1|x|y"})
	g2 := sessionGuard(t, m, r2)
	if _, err := g2.OnceUsingID(1); err != nil {
		t.Fatal(err)
	}
	if err := g2.LogoutCurrentDevice(); err != nil {
		t.Fatal(err)
	}
	if ck := cookieNamed(r2.w, g.RecallerName()); ck == nil || ck.MaxAge >= 0 {
		t.Errorf("recaller cookie not expired: %+v", ck)
	}
	if p.users[0].Token != "" {
		t.Error("LogoutCurrentDevice cycled the remember token")
	}
}

func TestLogoutOtherDevices(t *testing.T) {
	p := newProvider()
	d := events.New()
	m := newManager(p, d)
	r := newRequest(t, "POST", "/login", "")
	g := sessionGuard(t, m, r)
	if err := g.LogoutOtherDevices("secret"); err != nil {
		t.Errorf("guest LogoutOtherDevices = %v", err)
	}
	if _, err := g.LoginUsingID(1, true); err != nil {
		t.Fatal(err)
	}
	if err := g.LogoutOtherDevices("wrong"); !errors.Is(err, auth.ErrPasswordMismatch) {
		t.Errorf("wrong password = %v", err)
	}
	rec := record(d)
	if err := g.LogoutOtherDevices("secret"); err != nil {
		t.Fatal(err)
	}
	if p.rehash != 1 || rec.String() != "OtherDeviceLogout" {
		t.Errorf("rehash = %d, events = %s", p.rehash, rec)
	}
}

func TestOnce(t *testing.T) {
	p := newProvider()
	d := events.New()
	rec := record(d)
	m := newManager(p, d)
	r := newRequest(t, "GET", "/", "")
	g := sessionGuard(t, m, r)
	if ok, _ := g.Once(auth.Credentials{"email": "taylor@example.com", "password": "nope"}); ok {
		t.Error("Once with a bad password")
	}
	if ok, err := g.Once(auth.Credentials{"email": "taylor@example.com", "password": "secret"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if r.st.Has(g.SessionKey()) {
		t.Error("Once stored the user in the session")
	}
	if rec.String() != "Attempting,Failed,Attempting,Validated,Authenticated" {
		t.Errorf("events = %s", rec)
	}
	if u, _ := g.Authenticate(); u == nil {
		t.Error("Authenticate after Once")
	}
	g.ForgetUser()
	if g.HasUser() {
		t.Error("HasUser after ForgetUser")
	}
}

func TestLoginWithoutSession(t *testing.T) {
	m := newManager(newProvider(), events.New())
	r := newRequest(t, "POST", "/", "")
	httpKit.SetSession(r.c, nil)
	g := sessionGuard(t, m, r)
	if _, err := g.LoginUsingID(1, false); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("err = %v", err)
	}
	var ae *auth.AuthenticationError
	if _, err := g.Authenticate(); !errors.As(err, &ae) || ae.Guards[0] != "web" {
		t.Errorf("Authenticate = %v", err)
	}
}

func TestBasic(t *testing.T) {
	m := newManager(newProvider(), events.New())
	r := newRequest(t, "GET", "/", "")
	err := sessionGuard(t, m, r).Basic("", nil)
	if he, ok := errors.AsType[*errors.HTTPError](err); !ok || he.Status != 401 || he.Headers.Get("WWW-Authenticate") != "Basic" {
		t.Fatalf("Basic without credentials = %v", err)
	}
	r2 := newRequest(t, "GET", "/", "")
	r2.c.R.SetBasicAuth("taylor@example.com", "secret")
	g := sessionGuard(t, m, r2)
	if err := g.Basic("", nil); err != nil || !g.Check() {
		t.Fatalf("Basic = %v", err)
	}
	if !r2.st.Has(g.SessionKey()) {
		t.Error("Basic did not sign in")
	}
	if err := g.Basic("", nil); err != nil {
		t.Error("Basic when signed in")
	}
	r3 := newRequest(t, "GET", "/", "")
	r3.c.R.SetBasicAuth("taylor@example.com", "secret")
	g3 := sessionGuard(t, m, r3)
	if err := g3.OnceBasic("email", auth.Credentials{"active": 1}); err != nil || r3.st.Has(g3.SessionKey()) {
		t.Errorf("OnceBasic = %v", err)
	}
	r4 := newRequest(t, "GET", "/", "")
	r4.c.R.SetBasicAuth("taylor@example.com", "nope")
	if err := sessionGuard(t, m, r4).OnceBasic("", nil); err == nil || !strings.Contains(err.Error(), "Invalid credentials") {
		t.Errorf("OnceBasic bad password = %v", err)
	}
}
