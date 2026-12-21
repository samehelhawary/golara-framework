package routing

import (
	"errors"
	"maps"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
)

// fakeSession is a minimal http.Session for tests.
type fakeSession struct {
	data  map[string]any
	flash map[string]any
	input map[string]any
	prev  string
}

func newFakeSession() *fakeSession {
	return &fakeSession{data: map[string]any{}, flash: map[string]any{}}
}

func (s *fakeSession) ID() string { return "id" }
func (s *fakeSession) Get(k string) (any, bool) {
	if v, ok := s.flash[k]; ok {
		return v, true
	}
	v, ok := s.data[k]
	return v, ok
}
func (s *fakeSession) Put(k string, v any) { s.data[k] = v }
func (s *fakeSession) Has(k string) bool   { _, ok := s.Get(k); return ok }
func (s *fakeSession) Forget(keys ...string) {
	for _, k := range keys {
		delete(s.data, k)
	}
}
func (s *fakeSession) Pull(k string) (any, bool) {
	v, ok := s.data[k]
	delete(s.data, k)
	return v, ok
}
func (s *fakeSession) All() map[string]any           { return maps.Clone(s.data) }
func (s *fakeSession) Flash(k string, v any)         { s.flash[k] = v }
func (s *fakeSession) Now(k string, v any)           { s.flash[k] = v }
func (s *fakeSession) Reflash()                      {}
func (s *fakeSession) Keep(...string)                {}
func (s *fakeSession) FlashInput(in map[string]any)  { s.input = in }
func (s *fakeSession) OldInput(k string) (any, bool) { v, ok := s.input[k]; return v, ok }
func (s *fakeSession) Token() string                 { return "token" }
func (s *fakeSession) RegenerateToken()              {}
func (s *fakeSession) Regenerate() error             { return nil }
func (s *fakeSession) RegenerateAndDestroy() error   { return nil }
func (s *fakeSession) Invalidate() error             { return nil }
func (s *fakeSession) PreviousURL() string           { return s.prev }
func (s *fakeSession) SetPreviousURL(u string)       { s.prev = u }

var _ http.Session = (*fakeSession)(nil)

type redirectEnv struct {
	r   *Router
	g   *URLGenerator
	c   *http.Ctx
	w   *httptest.ResponseRecorder
	ses *fakeSession
}

func newRedirectEnv(t *testing.T, method, target string) *redirectEnv {
	t.Helper()
	r := New()
	r.Get("bar", noop).As("home")
	r.Get("bar/{id}", noop).As("item")
	g := NewURLGenerator(r, WithKeys("secret"))
	w := httptest.NewRecorder()
	c := httpKit.Acquire(w, httptest.NewRequest(method, target, nil))
	t.Cleanup(func() { httpKit.Release(c) })
	s := newFakeSession()
	httpKit.SetSession(c, s)
	return &redirectEnv{r: r, g: g, c: c, w: w, ses: s}
}

func TestRedirectBasic(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/")
	rr := e.g.Redirect(e.c).To("bar")
	eq(t, "http://foo.com/bar", rr.TargetURL())
	if rr.StatusCode() != 302 {
		t.Fatal(rr.StatusCode())
	}
	if err := rr.Send(); err != nil {
		t.Fatal(err)
	}
	if e.w.Code != 302 || e.w.Header().Get("Location") != "http://foo.com/bar" {
		t.Fatalf("got %d %q", e.w.Code, e.w.Header().Get("Location"))
	}
	if !strings.Contains(e.w.Body.String(), `Redirecting to <a href="http://foo.com/bar">`) {
		t.Fatalf("body = %s", e.w.Body.String())
	}
}

func TestRedirectComplex(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/")
	err := e.g.Redirect(e.c).Secure("bar").Status(303).
		WithHeaders(map[string]string{"X-RateLimit-Limit": "60", "X-RateLimit-Remaining": "59"}).
		WithCookie(&stdhttp.Cookie{Name: "a", Value: "b"}).
		Send()
	if err != nil {
		t.Fatal(err)
	}
	h := e.w.Header()
	if e.w.Code != 303 || h.Get("Location") != "https://foo.com/bar" || h.Get("X-RateLimit-Limit") != "60" || h.Get("X-RateLimit-Remaining") != "59" {
		t.Fatalf("got %d %v", e.w.Code, h)
	}
	if !strings.Contains(h.Get("Set-Cookie"), "a=b") {
		t.Fatal("cookie not sent")
	}
}

func TestRedirectGuestAndIntended(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/bar?x=1")
	httpKit.SetRoute(e.c, &Route{uri: "bar"})
	rr := e.g.Redirect(e.c).Guest("login")
	eq(t, "http://foo.com/login", rr.TargetURL())
	eq(t, "http://foo.com/bar?x=1", IntendedURL(e.c))

	// A POST stores the previous URL instead.
	e = newRedirectEnv(t, "POST", "http://foo.com/bar")
	e.c.R.Header.Set("Referer", "http://foo.com/form")
	e.g.Redirect(e.c).Guest("login")
	eq(t, "http://foo.com/form", IntendedURL(e.c))

	rr = e.g.Redirect(e.c).Intended()
	eq(t, "http://foo.com/form", rr.TargetURL())
	eq(t, "", IntendedURL(e.c))

	eq(t, "http://foo.com", e.g.Redirect(e.c).Intended().TargetURL())
	eq(t, "http://foo.com/bar", e.g.Redirect(e.c).Intended("bar").TargetURL())

	e.g.Redirect(e.c).SetIntendedURL("http://foo.com/x")
	eq(t, "http://foo.com/x", IntendedURL(e.c))
	SetIntendedURL(e.c, "http://foo.com/y")
	eq(t, "http://foo.com/y", IntendedURL(e.c))
}

func TestRedirectBackRefreshAway(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/bar")
	e.c.R.Header.Set("Referer", "http://foo.com/prev")
	eq(t, "http://foo.com/prev", e.g.Redirect(e.c).Back().TargetURL())
	e.c.R.Header.Del("Referer")
	eq(t, "http://foo.com/fb", e.g.Redirect(e.c).Back("fb").TargetURL())
	eq(t, "http://foo.com/bar", e.g.Redirect(e.c).Refresh().TargetURL())
	eq(t, "bar", e.g.Redirect(e.c).Away("bar").TargetURL())
	eq(t, "https://example.com/path?foo=bar", e.g.Redirect(e.c).Away("https://example.com/path?foo=bar").TargetURL())
}

func TestRedirectToRoutes(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/")
	eq(t, "http://foo.com/bar", e.g.Redirect(e.c).Route("home").TargetURL())
	eq(t, "http://foo.com/bar/3", e.g.Redirect(e.c).Route("item", 3).TargetURL())
	s := e.g.Redirect(e.c).SignedRoute("home").TargetURL()
	if !strings.HasPrefix(s, "http://foo.com/bar?signature=") {
		t.Fatal(s)
	}
	s = e.g.Redirect(e.c).TemporarySignedRoute("home", time.Now().Add(time.Hour)).TargetURL()
	if !strings.Contains(s, "expires=") {
		t.Fatal(s)
	}
	for _, rr := range []*RedirectResponse{
		e.g.Redirect(e.c).Route("missing"),
		e.g.Redirect(e.c).SignedRoute("missing"),
		e.g.Redirect(e.c).TemporarySignedRoute("missing", time.Now()),
	} {
		var rnf *RouteNotFoundError
		if !errors.As(rr.Send(), &rnf) || rr.Err() == nil {
			t.Fatal("want RouteNotFoundError from Send")
		}
	}
}

func TestRedirectWithFlashData(t *testing.T) {
	e := newRedirectEnv(t, "POST", "http://foo.com/?name=taylor")
	err := e.g.Redirect(e.c).To("bar").
		With("status", "ok").
		WithMany(map[string]any{"a": 1}).
		WithInput().
		WithErrors(map[string][]string{"name": {"required"}}).
		WithErrors(map[string][]string{"x": {"bad"}}, "login").
		Send()
	if err != nil {
		t.Fatal(err)
	}
	if e.ses.flash["status"] != "ok" || e.ses.flash["a"] != 1 {
		t.Fatalf("flash = %v", e.ses.flash)
	}
	if e.ses.input["name"] != "taylor" {
		t.Fatalf("input = %v", e.ses.input)
	}
	bags := e.ses.flash[SessionErrorsKey].(map[string]map[string][]string)
	if bags["default"]["name"][0] != "required" || bags["login"]["x"][0] != "bad" {
		t.Fatalf("errors = %v", bags)
	}

	e.g.Redirect(e.c).WithInput(map[string]any{"q": "1", "nested": map[string]any{"f": &http.UploadedFile{}, "k": "v"}, "file": &http.UploadedFile{}})
	if _, ok := e.ses.input["file"]; ok || e.ses.input["q"] != "1" || e.ses.input["nested"].(map[string]any)["k"] != "v" {
		t.Fatalf("input = %v", e.ses.input)
	}
}

func TestRedirectFragments(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/")
	rr := e.g.Redirect(e.c).To("bar").WithFragment("#section")
	eq(t, "http://foo.com/bar#section", rr.TargetURL())
	rr.WithFragment("other")
	eq(t, "http://foo.com/bar#other", rr.TargetURL())
	eq(t, "http://foo.com/bar", rr.WithoutFragment().TargetURL())
}

func TestRedirectErrors(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/")
	if err := e.g.Redirect(e.c).Send(); err == nil {
		t.Fatal("empty target must fail")
	}
	if err := e.g.Redirect(e.c).To("x").Status(200).Send(); err == nil {
		t.Fatal("non-redirect status must fail")
	}

	httpKit.SetSession(e.c, nil)
	for _, rr := range []*RedirectResponse{
		e.g.Redirect(e.c).To("x").With("a", 1),
		e.g.Redirect(e.c).To("x").WithInput(),
		e.g.Redirect(e.c).To("x").WithErrors(nil),
		e.g.Redirect(e.c).Intended(),
	} {
		if !errors.Is(rr.Send(), ErrNoSession) {
			t.Fatal("want ErrNoSession")
		}
	}
	eq(t, "", IntendedURL(e.c))
}

// A guest on a route without a session, such as an API route called
// without "Accept: application/json", is sent to the login page; there is
// no session to remember the URL in, so it is not remembered.
func TestGuestRedirectWithoutASession(t *testing.T) {
	e := newRedirectEnv(t, "GET", "http://foo.com/api/tickets")
	httpKit.SetSession(e.c, nil)
	if err := e.g.Redirect(e.c).Guest("/login").Send(); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if e.w.Code != 302 {
		t.Fatalf("status %d, want 302", e.w.Code)
	}
	eq(t, "http://foo.com/login", e.w.Header().Get("Location"))
	eq(t, "", IntendedURL(e.c))
}

func TestRedirectHeadAndRouterGenerator(t *testing.T) {
	r := New()
	r.Get("from", func(c *http.Ctx) error { return Redirect(c).Route("to").Send() })
	r.Get("to", noop).As("to")
	w := serve(t, r, "GET", "http://foo.com/from")
	if w.Code != 302 || w.Header().Get("Location") != "http://foo.com/to" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
	}
	w = serve(t, r, "HEAD", "http://foo.com/from")
	if w.Code != 302 || w.Body.Len() != 0 {
		t.Fatalf("HEAD got %d %q", w.Code, w.Body.String())
	}
}

func TestMergeErrorBagsFromStoredSession(t *testing.T) {
	dst := map[string]map[string][]string{}
	mergeErrorBags(dst, map[string]any{
		"login": map[string]any{"email": []any{"The email is invalid.", 3}},
		"bad":   "x",
	})
	if got := dst["login"]["email"]; len(got) != 1 || got[0] != "The email is invalid." {
		t.Fatalf("login bag = %v", dst["login"])
	}
	if _, ok := dst["bad"]; ok {
		t.Error("malformed bag should be skipped")
	}
	mergeErrorBags(dst, map[string]any{"x": map[string]any{"f": []string{"y"}}})
	if dst["x"]["f"][0] != "y" {
		t.Error("[]string messages lost")
	}
}
