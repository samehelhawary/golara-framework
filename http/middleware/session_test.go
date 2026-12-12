package middleware

import (
	"bytes"
	"context"
	stderrors "errors"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/sessionkit"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

var testKey = bytes.Repeat([]byte("k"), 32)

func testEnc() *crypt.Encrypter { return crypt.MustNew(testKey, crypt.AES256CBC) }

// sharedManager returns a manager whose "shared" driver keeps sessions in
// one memory handler, so sessions persist across requests.
func sharedManager(mut ...func(*session.Config)) *session.Manager {
	cfg := session.DefaultConfig()
	cfg.Driver = "shared"
	for _, m := range mut {
		m(&cfg)
	}
	mgr := session.NewManager(cfg, testEnc())
	h := session.NewMemoryHandler(cfg.Lifetime)
	mgr.Extend("shared", func(session.Config) (session.Handler, error) { return h, nil })
	return mgr
}

// browser keeps the cookies a server sets, like a user agent.
type browser struct {
	jar   map[string]string
	clock *chrono.Fake
}

func newBrowser() *browser {
	return &browser{jar: map[string]string{}, clock: chrono.NewFake(epoch)}
}

func (b *browser) do(h stdhttp.Handler, method, target string, body string, headers ...string) *httptest.ResponseRecorder {
	var r *stdhttp.Request
	if body != "" {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	for n, v := range b.jar {
		r.AddCookie(&stdhttp.Cookie{Name: n, Value: v})
	}
	r = withClock(r, b.clock)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	for _, ck := range rec.Result().Cookies() {
		if ck.MaxAge < 0 {
			delete(b.jar, ck.Name)
		} else {
			b.jar[ck.Name] = ck.Value
		}
	}
	return rec
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *stdhttp.Cookie {
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

// decryptCookie reverses EncryptCookies for assertions.
func decryptCookie(t *testing.T, name, raw string) string {
	t.Helper()
	u, err := url.QueryUnescape(raw)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := testEnc().DecryptString(u)
	if err != nil {
		t.Fatalf("decrypt %s: %v", name, err)
	}
	v, ok := crypt.ValidateCookiePrefix(name, plain, [][]byte{testKey})
	if !ok {
		t.Fatalf("cookie %s has a bad prefix", name)
	}
	return v
}

// encryptCookie produces a request cookie value as EncryptCookies sends it.
func encryptCookie(t *testing.T, enc *crypt.Encrypter, name, value string) string {
	t.Helper()
	v, err := enc.EncryptString(crypt.CookiePrefix(name, enc.Key()) + value)
	if err != nil {
		t.Fatal(err)
	}
	return url.QueryEscape(v)
}

// webRouter builds a router with the web stack in the source order.
func webRouter(mgr *session.Manager, csrf CSRFConfig, routes func(r *routing.Router)) *routing.Router {
	r := routing.New()
	csrf.Session = mgr.Config()
	r.Use(
		EncryptCookies(testEnc(), EncryptCookiesOptions{}),
		StartSession(mgr),
		ShareErrorsFromSession(),
		PreventRequestForgery(testEnc(), csrf),
	)
	routes(r)
	return r
}

func counter(c *http.Ctx) error {
	n := 0
	if v, ok := c.Session().Get("n"); ok {
		switch t := v.(type) {
		case int:
			n = t
		case float64:
			n = int(t)
		}
	}
	c.Session().Put("n", n+1)
	return c.String(200, fmt.Sprint(n+1))
}

func TestStartSessionPersistsAcrossRequests(t *testing.T) {
	mgr := sharedManager()
	r := webRouter(mgr, CSRFConfig{}, func(r *routing.Router) { r.Get("/", counter) })
	b := newBrowser()
	res := b.do(r, "GET", "/", "")
	if res.Body.String() != "1" {
		t.Fatalf("first: %s", res.Body)
	}
	ck := cookieNamed(res, "golara_session")
	if ck == nil {
		t.Fatalf("no session cookie: %v", res.Header())
	}
	id := decryptCookie(t, ck.Name, ck.Value)
	if !session.IsValidID(id) || ck.Path != "/" || !ck.HttpOnly || ck.SameSite != stdhttp.SameSiteLaxMode {
		t.Errorf("cookie: %+v (id %q)", ck, id)
	}
	if want := epoch.Add(120 * time.Minute); !ck.Expires.Equal(want) {
		t.Errorf("expires %v, want %v", ck.Expires, want)
	}
	if res := b.do(r, "GET", "/", ""); res.Body.String() != "2" {
		t.Fatalf("second: %s", res.Body)
	}
	if got := decryptCookie(t, "golara_session", b.jar["golara_session"]); got != id {
		t.Errorf("session ID changed: %s -> %s", id, got)
	}
}

func TestStartSessionCookieOptions(t *testing.T) {
	mgr := sharedManager(func(c *session.Config) {
		c.ExpireOnClose = true
		c.Path = "/app"
		c.Domain = "example.com"
		c.Secure = true
		c.HTTPOnly = false
		c.SameSite = "strict"
		c.Partitioned = true
		c.Cookie = "sid"
	})
	m := StartSession(mgr)
	res := run(t, m, ok, req("GET", "/"))
	ck := cookieNamed(res, "sid")
	if ck == nil || !ck.Expires.IsZero() || ck.Path != "/app" || ck.Domain != "example.com" ||
		!ck.Secure || ck.HttpOnly || ck.SameSite != stdhttp.SameSiteStrictMode || !ck.Partitioned {
		t.Fatalf("cookie: %+v", ck)
	}
	for in, want := range map[string]stdhttp.SameSite{"Lax": stdhttp.SameSiteLaxMode, "none": stdhttp.SameSiteNoneMode, "": 0} {
		if got := sameSite(in); got != want {
			t.Errorf("sameSite(%q) = %v", in, got)
		}
	}
}

func TestStartSessionArrayDriverSendsNoCookie(t *testing.T) {
	cfg := session.DefaultConfig()
	cfg.Driver = "array"
	res := run(t, StartSession(session.NewManager(cfg, nil)), func(c *http.Ctx) error {
		if c.Session() == nil {
			return stderrors.New("no session")
		}
		return nil
	}, req("GET", "/"))
	if res.Code != 200 || len(res.Result().Cookies()) != 0 {
		t.Fatalf("%d %v", res.Code, res.Header())
	}
}

func TestStartSessionPreviousURL(t *testing.T) {
	mgr := sharedManager()
	var prev string
	r := webRouter(mgr, CSRFConfig{}, func(r *routing.Router) {
		r.Get("/page", ok).As("page")
		r.Get("/prev", func(c *http.Ctx) error {
			prev = c.Session().PreviousURL()
			return c.String(200, "")
		})
	})
	b := newBrowser()
	b.do(r, "GET", "/page?x=1", "")
	b.do(r, "GET", "/page?ajax", "", "X-Requested-With", "XMLHttpRequest")
	b.do(r, "GET", "/page?prefetch", "", "Purpose", "prefetch")
	b.do(r, "GET", "/page?pre", "", "Precognition", "true")
	b.do(r, "GET", "/prev", "")
	if prev != "http://example.com/page?x=1" {
		t.Fatalf("previous URL %q", prev)
	}
	b.do(r, "GET", "/prev", "")
	if prev != "http://example.com/prev" {
		t.Fatalf("previous URL %q", prev)
	}
	// Without a matched route nothing is recorded.
	var st http.Session
	run(t, StartSession(mgr), func(c *http.Ctx) error { st = c.Session(); return nil },
		req("GET", "/noroute"), func(c *http.Ctx) { httpKit.SetRoute(c, nil) })
	if st.PreviousURL() != "" {
		t.Errorf("unexpected previous URL %q", st.PreviousURL())
	}
}

func TestStartSessionSavesWhenHandlerFails(t *testing.T) {
	mgr := sharedManager()
	r := webRouter(mgr, CSRFConfig{}, func(r *routing.Router) {
		r.Get("/fail", func(c *http.Ctx) error {
			c.Session().Flash("status", "kept")
			return errors.HTTP(422, "nope")
		})
		r.Get("/read", func(c *http.Ctx) error {
			v, _ := c.Session().Get("status")
			return c.String(200, fmt.Sprint(v))
		})
	})
	b := newBrowser()
	if res := b.do(r, "GET", "/fail", ""); res.Code != 422 || cookieNamed(res, "golara_session") == nil {
		t.Fatalf("fail: %d %v", res.Code, res.Header())
	}
	if res := b.do(r, "GET", "/read", ""); res.Body.String() != "kept" {
		t.Fatalf("flash lost: %q", res.Body)
	}
}

func TestStartSessionInvalidIDGetsNewSession(t *testing.T) {
	mgr := sharedManager()
	m := StartSession(mgr)
	var id string
	r := req("GET", "/")
	r.AddCookie(&stdhttp.Cookie{Name: "golara_session", Value: "../../etc"})
	run(t, m, func(c *http.Ctx) error { id = c.Session().ID(); return nil }, r)
	if !session.IsValidID(id) {
		t.Fatalf("id %q", id)
	}
}

func TestStartSessionCookieDriver(t *testing.T) {
	cfg := session.DefaultConfig()
	cfg.Driver = "cookie"
	mgr := session.NewManager(cfg, nil)
	r := routing.New()
	r.Use(EncryptCookies(testEnc(), EncryptCookiesOptions{}), StartSession(mgr))
	r.Get("/", counter)
	r.Get("/logout", func(c *http.Ctx) error { return c.Session().Invalidate() })
	b := newBrowser()
	b.do(r, "GET", "/", "")
	if len(b.jar) != 2 {
		t.Fatalf("want ID and data cookies, got %v", b.jar)
	}
	if res := b.do(r, "GET", "/", ""); res.Body.String() != "2" {
		t.Fatalf("second: %s", res.Body)
	}
	id := decryptCookie(t, "golara_session", b.jar["golara_session"])
	data := decryptCookie(t, id, b.jar[id])
	if !strings.Contains(data, `"expires"`) {
		t.Errorf("data cookie %s", data)
	}
	b.do(r, "GET", "/logout", "")
	if _, ok := b.jar[id]; ok {
		t.Errorf("old data cookie kept: %v", b.jar)
	}
	if got := queuedCookie(nil, cfg, session.QueuedCookie{Name: "x", Value: "v"}); !got.Expires.IsZero() || got.MaxAge != 0 {
		t.Errorf("browser-session cookie: %+v", got)
	}
}

type failingHandler struct{ session.Handler }

var errWrite = stderrors.New("disk full")

func (failingHandler) Write(context.Context, string, []byte) error { return errWrite }

func TestStartSessionErrors(t *testing.T) {
	cfg := session.DefaultConfig()
	cfg.Driver = "redis"
	if res := run(t, StartSession(session.NewManager(cfg, nil)), ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("unsupported driver: %d", res.Code)
	}
	cfg.Driver = "array"
	cfg.Encrypt = true
	if res := run(t, StartSession(session.NewManager(cfg, nil)), ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("encrypt without encrypter: %d", res.Code)
	}

	cfg = session.DefaultConfig()
	cfg.Driver = "failing"
	mgr := session.NewManager(cfg, nil)
	mgr.Extend("failing", func(c session.Config) (session.Handler, error) {
		return failingHandler{session.NewMemoryHandler(c.Lifetime)}, nil
	})
	// Nothing written: the save error is returned.
	var got error
	m := StartSession(mgr, OnSessionSaveError(func(_ *http.Ctx, err error) { got = err }))
	if res := run(t, m, func(*http.Ctx) error { return nil }, req("GET", "/")); res.Code != 500 || got != nil {
		t.Errorf("returned save error: %d %v", res.Code, got)
	}
	// Response written: the error goes to the handler.
	if res := run(t, m, ok, req("GET", "/")); res.Code != 200 || !stderrors.Is(got, errWrite) {
		t.Errorf("reported save error: %d %v", res.Code, got)
	}
	// Default handler ignores it.
	if res := run(t, StartSession(mgr), ok, req("GET", "/")); res.Code != 200 {
		t.Errorf("default: %d", res.Code)
	}

	cfg.Lottery = [2]int{1, 1}
	cfg.Driver = "gcfail"
	mgr = session.NewManager(cfg, nil)
	mgr.Extend("gcfail", func(session.Config) (session.Handler, error) { return gcFail{session.NewNullHandler()}, nil })
	if res := run(t, StartSession(mgr), ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("gc error: %d", res.Code)
	}
	cfg.Driver = "readfail"
	mgr = session.NewManager(cfg, nil)
	mgr.Extend("readfail", func(session.Config) (session.Handler, error) { return readFail{session.NewNullHandler()}, nil })
	if res := run(t, StartSession(mgr), ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("read error: %d", res.Code)
	}
}

type gcFail struct{ session.Handler }

func (gcFail) GC(context.Context, time.Duration) (int, error) { return 0, errWrite }

type readFail struct{ session.Handler }

func (readFail) Read(context.Context, string) ([]byte, error) { return nil, errWrite }

func TestStartSessionHooks(t *testing.T) {
	mgr := sharedManager()
	var saved *session.Store
	hooks := &sessionkit.Hooks{
		Flush: true,
		Seed:  map[string]any{"seeded": "yes"},
		Saved: func(s *session.Store) { saved = s },
	}
	r := req("GET", "/")
	r = r.WithContext(sessionkit.WithHooks(r.Context(), hooks))
	var during any
	run(t, StartSession(mgr), func(c *http.Ctx) error {
		during, _ = c.Session().Get("seeded")
		c.Session().Put("put", 1)
		return nil
	}, r)
	if during != "yes" || !hooks.Started {
		t.Fatalf("seed not applied: %v started=%v", during, hooks.Started)
	}
	if saved == nil {
		t.Fatal("Saved hook not called")
	}
	if v, _ := saved.Get("put"); v != 1 {
		t.Errorf("saved session = %v", saved.All())
	}
	// Without hooks nothing changes.
	run(t, StartSession(mgr), ok, req("GET", "/"))
	if sessionkit.HooksFrom(context.Background()) != nil {
		t.Errorf("HooksFrom on a bare context")
	}
}
