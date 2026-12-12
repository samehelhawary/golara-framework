package testing

import (
	"fmt"
	"io"
	stdhttp "net/http"
	"strings"
	"sync"
	stdtesting "testing"
	"time"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/view"
)

const testKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

// failures records the failures an assertion reports, so tests can check
// both that bad responses fail and that good ones pass.
type failures struct {
	stdtesting.TB
	mu   sync.Mutex
	msgs []string
}

func record(t *stdtesting.T) *failures { return &failures{TB: t} }

func (f *failures) Errorf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, fmt.Sprintf(format, args...))
}

func (f *failures) Fatalf(format string, args ...any) { f.Errorf(format, args...) }

func (f *failures) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.msgs
	f.msgs = nil
	return m
}

// expectFail runs fn and checks it reported a failure containing want.
func (f *failures) expectFail(t *stdtesting.T, want string, fn func()) {
	t.Helper()
	fn()
	got := f.take()
	for _, m := range got {
		if strings.Contains(m, want) {
			return
		}
	}
	t.Errorf("expected a failure containing %q, got %q", want, got)
}

// expectPass runs fn and checks it reported nothing.
func (f *failures) expectPass(t *stdtesting.T, fn func()) {
	t.Helper()
	fn()
	if got := f.take(); len(got) > 0 {
		t.Errorf("unexpected failures: %q", got)
	}
}

func noEnv(string) (string, bool) { return "", false }

type pageView struct{}

func (pageView) Name() string { return "testing.page" }

func (pageView) Render(w *katana.Writer, data any) error {
	m, _ := data.(map[string]any)
	katana.Escape(w, fmt.Sprint(m["title"]))
	return nil
}

var registerViews = sync.OnceFunc(func() { view.Register(pageView{}) })

func routes(r *routing.Router) {
	r.Get("/", func(c *http.Ctx) error { return c.String(200, "<b>Hello</b> & welcome") }).As("home")
	r.Get("/json", func(c *http.Ctx) error {
		return c.JSON(200, map[string]any{"data": map[string]any{"id": 1, "name": "Taylor", "tags": []string{"a", "b"}}})
	})
	r.Post("/form", func(c *http.Ctx) error {
		return c.JSON(201, map[string]any{"name": c.InputString("name"), "tag": c.InputString("tags.1"), "user": c.InputString("user.email")})
	})
	r.Post("/upload", func(c *http.Ctx) error {
		f, err := c.FormFile("avatar")
		if err != nil {
			return err
		}
		return c.String(200, f.ClientName()+":"+fmt.Sprint(f.Size()))
	})
	r.Put("/json", func(c *http.Ctx) error { return c.JSON(200, map[string]any{"got": c.Input("title")}) })
	r.Get("/headers", func(c *http.Ctx) error {
		return c.SetHeader("X-Echo", c.R.Header.Get("X-Test")+"|"+c.R.Header.Get("Authorization")).String(200, c.R.Host+"|"+c.R.RemoteAddr)
	})
	r.Get("/redirect", func(c *http.Ctx) error { return c.Redirect(302, "/json") })
	r.Get("/redirect-home", func(c *http.Ctx) error { return c.Redirect(302, "http://localhost/") })
	r.Get("/back", func(c *http.Ctx) error { return routing.Redirect(c).Back().Send() })
	r.Get("/signed", func(c *http.Ctx) error { return c.String(200, "signed") }).As("signed")
	r.Get("/to-signed", func(c *http.Ctx) error {
		u, err := routing.URLFor(c).SignedRoute("signed")
		if err != nil {
			return err
		}
		return c.Redirect(302, u)
	})
	r.Get("/cookie", func(c *http.Ctx) error {
		c.SetCookie(&stdhttp.Cookie{Name: "flavour", Value: "oat", Path: "/"})
		c.SetCookie(&stdhttp.Cookie{Name: "gone", Value: "", Path: "/", MaxAge: -1})
		got, _ := c.Cookie("sent")
		return c.String(200, "sent="+got)
	}).Middleware("web")
	r.Get("/plain-cookie", func(c *http.Ctx) error {
		got, _ := c.Cookie("sent")
		c.SetCookie(&stdhttp.Cookie{Name: "plain", Value: "v", Path: "/"})
		return c.String(200, "sent="+got)
	})
	r.Get("/view", func(c *http.Ctx) error {
		return c.View(200, "testing.page", map[string]any{"title": "<Hi>", "count": 2})
	})
	r.Get("/stream", func(c *http.Ctx) error {
		return c.Stream(200, "text/plain", func(w io.Writer) error {
			_, err := w.Write([]byte("chunk"))
			return err
		})
	})
	r.Get("/download", func(c *http.Ctx) error {
		c.SetHeader("Content-Disposition", http.ContentDisposition("attachment", "report.csv"))
		return c.String(200, "a,b")
	})
	r.Post("/validate", func(c *http.Ctx) error {
		return c.JSON(422, map[string]any{"message": "The name field is required.", "errors": map[string]any{
			"name":  []string{"The name field is required."},
			"email": []string{"The email must be a valid email address."},
		}})
	})
	r.Get("/empty", func(c *http.Ctx) error { return c.NoContent(204) })
	r.Get("/boom", func(*http.Ctx) error { return fmt.Errorf("database down") })
	r.Get("/now", func(c *http.Ctx) error { return c.String(200, chrono.Now(c).UTC().Format(time.RFC3339)) })
}

func newTestApp(t *stdtesting.T, opts ...Option) *App {
	t.Helper()
	registerViews()
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(routes)
	}
	return NewApp(t, build, append([]Option{Config("app.key", testKey)}, opts...)...)
}

func TestStatusAssertions(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f

	f.expectPass(t, func() { app.Get("/").AssertOk().AssertSuccessful() })
	f.expectFail(t, "Expected response status code [201] but received 200", func() { app.Get("/").AssertCreated() })
	f.expectPass(t, func() { app.Get("/nope").AssertNotFound().AssertClientError() })
	f.expectPass(t, func() { app.Get("/empty").AssertNoContent() })
	f.expectFail(t, "The following error occurred during the last request:\n\ndatabase down", func() { app.Get("/boom").AssertOk() })
	f.expectPass(t, func() { app.Get("/boom").AssertInternalServerError().AssertServerError() })
	f.expectFail(t, "server error", func() { app.Get("/").AssertServerError() })
	f.expectPass(t, func() { app.Post("/validate", nil).AssertUnprocessable() })

	checks := map[int]func(r *Response) *Response{
		200: (*Response).AssertOk, 201: (*Response).AssertCreated, 202: (*Response).AssertAccepted,
		301: (*Response).AssertMovedPermanently, 302: (*Response).AssertFound, 304: (*Response).AssertNotModified,
		307: (*Response).AssertTemporaryRedirect, 308: (*Response).AssertPermanentRedirect,
		400: (*Response).AssertBadRequest, 401: (*Response).AssertUnauthorized, 402: (*Response).AssertPaymentRequired,
		403: (*Response).AssertForbidden, 404: (*Response).AssertNotFound, 405: (*Response).AssertMethodNotAllowed,
		406: (*Response).AssertNotAcceptable, 408: (*Response).AssertRequestTimeout, 409: (*Response).AssertConflict,
		410: (*Response).AssertGone, 415: (*Response).AssertUnsupportedMediaType, 422: (*Response).AssertUnprocessable,
		424: (*Response).AssertFailedDependency, 429: (*Response).AssertTooManyRequests,
		500: (*Response).AssertInternalServerError, 503: (*Response).AssertServiceUnavailable,
	}
	for code, fn := range checks {
		r := fakeResponse(f, app, code, "")
		f.expectPass(t, func() { fn(r) })
		other := fakeResponse(f, app, 299, "")
		f.expectFail(t, fmt.Sprintf("[%d]", code), func() { fn(other) })
	}
	f.expectPass(t, func() { fakeResponse(f, app, 301, "").AssertRedirection() })
}

// fakeResponse builds a Response with the given status and body without
// a request, for assertions that only read the response.
func fakeResponse(t TB, app *App, status int, body string) *Response {
	r := app.do(stdhttp.MethodGet, "http://localhost/empty", nil, nil, false)
	r.t = t
	r.err = nil
	r.rec.Code = status
	r.body = []byte(body)
	return r
}

func TestRequestsCarryDataHeadersAndFiles(t *stdtesting.T) {
	app := newTestApp(t)
	app.Post("/form", map[string]any{"name": "Taylor", "tags": []any{"x", "y"}, "user": map[string]any{"email": "t@example.com"}}).
		AssertCreated().AssertExactJSON(map[string]any{"name": "Taylor", "tag": "y", "user": "t@example.com"})
	app.PutJSON("/json", map[string]any{"title": "Hi"}).AssertOk().AssertJSON(map[string]any{"got": "Hi"})
	app.Post("/upload", map[string]any{"avatar": FakeFileSized("me.png", 2)}).AssertOk().AssertContent("me.png:2048")

	app.WithHeader("X-Test", "one").WithToken("secret").
		WithServerVariables(map[string]string{"REMOTE_ADDR": "10.0.0.9:1234", "HTTP_HOST": "example.test"})
	app.Get("/headers").AssertHeader("X-Echo", "one|Bearer secret").AssertContent("example.test|10.0.0.9:1234")
	app.WithoutToken().WithBasicAuth("a", "b").WithoutHeader("X-Test")
	app.Get("/headers").AssertHeader("X-Echo", "|Basic YTpi")
	app.FlushHeaders()
	app.Get("/headers").AssertHeader("X-Echo", "|")
}

func TestRedirects(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f

	f.expectPass(t, func() {
		app.Get("/redirect").AssertRedirect("/json").AssertRedirectContains("json").AssertLocation("http://localhost/json")
	})
	f.expectFail(t, "does not contain", func() { app.Get("/redirect").AssertRedirectContains("nope") })
	f.expectFail(t, "but received 200", func() { app.Get("/").AssertRedirect() })
	f.expectPass(t, func() { app.Get("/redirect-home").AssertRedirectToRoute("home") })
	f.expectPass(t, func() { app.From("/json").Get("/back").AssertRedirectBack() })
	f.expectPass(t, func() { app.Get("/to-signed").AssertRedirectToSignedRoute("signed") })
	f.expectFail(t, "not a redirect to a signed route", func() { app.Get("/redirect-home").AssertRedirectToSignedRoute("") })

	app.FollowingRedirects()
	r := app.Get("/redirect")
	f.expectPass(t, func() { r.AssertOk().AssertJSONPath("data.id", 1) })
	if len(r.Redirects()) != 1 || r.Redirects()[0].Status() != 302 {
		t.Errorf("redirect chain = %v", r.Redirects())
	}
}

func TestHeadersContentAndSee(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f
	r := app.Get("/")
	f.expectPass(t, func() {
		r.AssertHeader("Content-Type").AssertHeaderContains("Content-Type", "text/plain").AssertHeaderMissing("X-Nope").
			AssertContent("<b>Hello</b> & welcome").
			AssertSeeHTML("<b>Hello</b>").AssertSee("welcome").AssertSeeText("Hello", "welcome").
			AssertSeeInOrder("Hello", "welcome").AssertSeeTextInOrder("Hello", "welcome").AssertSeeHTMLInOrder("<b>", "</b>").
			AssertDontSee("<b>").AssertDontSeeHTML("<i>").AssertDontSeeText("<b>")
	})
	f.expectFail(t, "not present", func() { r.AssertHeader("X-Nope") })
	f.expectFail(t, "does not match", func() { r.AssertHeader("Content-Type", "x") })
	f.expectFail(t, "does not contain", func() { r.AssertHeaderContains("Content-Type", "json") })
	f.expectFail(t, "Unexpected header", func() { r.AssertHeaderMissing("Content-Type") })
	f.expectFail(t, "contains [&lt;b&gt;]", func() { r.AssertSee("<b>") })
	f.expectFail(t, "in the given order", func() { r.AssertSeeInOrder("welcome", "Hello") })
	f.expectFail(t, "does not contain", func() { r.AssertDontSeeHTML("<b>") })
	f.expectFail(t, "identical", func() { r.AssertContent("x") })

	f.expectPass(t, func() { app.Get("/download").AssertDownload("report.csv") })
	f.expectFail(t, "is not present", func() { app.Get("/download").AssertDownload("other.csv") })
	f.expectFail(t, "does not offer a file download", func() { r.AssertDownload() })

	f.expectPass(t, func() { app.Get("/stream").AssertStreamedContent("chunk") })
	f.expectFail(t, "streamed", func() { r.AssertStreamed() })
	f.expectFail(t, "unexpectedly streamed", func() { app.Get("/stream").AssertNotStreamed() })
}

func TestCookies(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f

	r := app.WithCookie("sent", "choc").Get("/cookie")
	f.expectPass(t, func() {
		r.AssertOk().AssertContent("sent=choc").AssertCookie("flavour", "oat").AssertCookieNotExpired("flavour").
			AssertCookieExpired("gone").AssertCookieMissing("nope")
	})
	if v, _ := r.CookieValue("flavour", false); v == "oat" {
		t.Errorf("the web group should encrypt cookies, got %q", v)
	}
	f.expectFail(t, "not present", func() { r.AssertCookie("nope") })
	f.expectFail(t, "does not match", func() { r.AssertCookie("flavour", "x") })
	f.expectFail(t, "is present", func() { r.AssertCookieMissing("flavour") })
	f.expectFail(t, "is not expired", func() { r.AssertCookieExpired("flavour") })
	f.expectFail(t, "is expired", func() { r.AssertCookieNotExpired("gone") })

	// The app's cookies come back on the next request.
	if _, ok := app.Cookie("flavour"); !ok {
		t.Errorf("the client did not keep the cookie")
	}
	if _, ok := app.Cookie("gone"); ok {
		t.Errorf("the client kept an expired cookie")
	}

	app.FlushCookies()
	f.expectPass(t, func() {
		app.WithUnencryptedCookie("sent", "raw").Get("/plain-cookie").AssertContent("sent=raw").AssertPlainCookie("plain", "v")
	})
	app.FlushCookies()
	f.expectPass(t, func() {
		app.WithoutCookieEncryption().WithCookie("sent", "raw2").Get("/plain-cookie").AssertContent("sent=raw2")
	})
}

func TestJSONAssertionsOnResponses(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f
	r := app.GetJSON("/json")
	f.expectPass(t, func() {
		r.AssertOk().
			AssertJSON(map[string]any{"data": map[string]any{"id": 1}}).
			AssertJSONPath("data.name", "Taylor").
			AssertJSONPaths(map[string]any{"data.id": 1, "data.tags.0": "a"}).
			AssertJSONPathCanonicalizing("data.tags", []any{"b", "a"}).
			AssertJSONPathsCanonicalizing(map[string][]any{"data.tags": {"b", "a"}}).
			AssertJSONFragment(map[string]any{"name": "Taylor"}).
			AssertJSONFragments(map[string]any{"id": 1}).
			AssertJSONMissing(map[string]any{"name": "Abigail"}).
			AssertJSONMissingExact(map[string]any{"name": "Taylor", "id": 2}).
			AssertJSONMissingPath("data.email").AssertJSONMissingPaths("x", "data.x").
			AssertJSONStructure([]any{map[string]any{"data": []any{"id", "name", "tags"}}}[0]).
			AssertJSONCount(2, "data.tags").AssertJSONIsArray("data.tags").AssertJSONIsObject("data").
			AssertJSON(func(j *JSON) { j.Has("data", func(d *JSON) { d.Where("id", 1).Etc() }) })
	})
	if got := r.JSON("data.name"); got != "Taylor" {
		t.Errorf("JSON(path) = %v", got)
	}
	var out struct{ Data struct{ ID int } }
	r.DecodeJSON(&out)
	if out.Data.ID != 1 {
		t.Errorf("DecodeJSON = %+v", out)
	}
	f.expectFail(t, "", func() { r.AssertJSONPath("data.name", "Abigail") })
	f.expectFail(t, "", func() { r.AssertExactJSON(map[string]any{"data": 1}) })
	f.expectFail(t, "", func() { r.AssertSimilarJSON(map[string]any{"data": 1}) })
	f.expectPass(t, func() { app.Get("/stream").AssertStreamed() })
}

func TestJSONValidationErrors(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f
	r := app.PostJSON("/validate", nil)
	f.expectPass(t, func() {
		r.AssertJSONValidationErrors([]string{"name", "email"}).
			AssertJSONValidationErrors(map[string]string{"email": "valid email"}).
			AssertJSONValidationErrorFor("name").
			AssertOnlyJSONValidationErrors([]string{"name", "email"}).
			AssertJSONMissingValidationErrors("password")
	})
	f.expectFail(t, "Failed to find a validation error in the response for key: 'password'", func() { r.AssertJSONValidationErrors("password") })
	f.expectFail(t, "'email' => 'nope'", func() { r.AssertJSONValidationErrors(map[string]any{"email": "nope"}) })
	f.expectFail(t, "unexpected validation errors: 'email'", func() { r.AssertOnlyJSONValidationErrors("name") })
	f.expectFail(t, "unexpected validation error for key: 'name'", func() { r.AssertJSONMissingValidationErrors([]string{"name"}) })
	f.expectFail(t, "unexpected validation errors", func() { r.AssertJSONMissingValidationErrors(nil) })
	f.expectFail(t, "No validation errors", func() { app.GetJSON("/json").AssertJSONValidationErrors("name") })
	f.expectFail(t, "empty response", func() { app.Get("/empty").AssertJSONValidationErrors("name") })
	f.expectPass(t, func() { app.Get("/empty").AssertJSONMissingValidationErrors(nil) })
	f.expectPass(t, func() { app.GetJSON("/json").AssertJSONMissingValidationErrors(nil) })
}

func TestViewAssertions(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f
	r := app.Get("/view")
	f.expectPass(t, func() {
		r.AssertOk().AssertSee("<Hi>").AssertViewIs("testing.page").AssertViewHas("title").AssertViewHas("count", 2).
			AssertViewHas("count", func(v any) bool { return v == 2 }).
			AssertViewHasAll(map[string]any{"title": "<Hi>", "count": 2}).AssertViewMissing("nope")
	})
	if got := r.Views(); len(got) != 1 || got[0] != "testing.page" {
		t.Errorf("Views = %v", got)
	}
	if r.ViewData("count") != 2 || r.ViewData() == nil {
		t.Errorf("ViewData = %v", r.ViewData())
	}
	f.expectFail(t, "it is [testing.page]", func() { r.AssertViewIs("other") })
	f.expectFail(t, "has the key 'nope'", func() { r.AssertViewHas("nope") })
	f.expectFail(t, "equals", func() { r.AssertViewHas("count", 3) })
	f.expectFail(t, "passes the check", func() { r.AssertViewHas("count", func(any) bool { return false }) })
	f.expectFail(t, "does not have the key 'title'", func() { r.AssertViewMissing("title") })
	plain := app.Get("/")
	f.expectFail(t, "not a view", func() { plain.AssertViewIs("x") })
	f.expectFail(t, "not a view", func() { plain.AssertViewHas("x") })
	f.expectFail(t, "not a view", func() { plain.AssertViewMissing("x") })
	f.expectFail(t, "not a view", func() { plain.ViewData() })
}

type greeter interface{ Greet() string }

type englishGreeter struct{}

func (englishGreeter) Greet() string { return "hello" }

type frenchGreeter struct{}

func (frenchGreeter) Greet() string { return "bonjour" }

func TestAppHarness(t *stdtesting.T) {
	var booted bool
	app := NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
			WithBindings(func(c *container.Container) {
				container.Instance[greeter](c, englishGreeter{})
			})
	}, Swap[greeter](frenchGreeter{}), Config("app.name", "Harness"),
		Then(func(*App) { booted = true }))

	if !booted || !app.RunningUnitTests() || app.Environment() != "testing" {
		t.Errorf("booted=%v env=%s", booted, app.Environment())
	}
	if got := Make[greeter](app).Greet(); got != "bonjour" {
		t.Errorf("Swap did not replace the binding: %s", got)
	}
	if foundation.Default() != app.App || foundation.FromContext(app.Context()) != app.App {
		t.Errorf("the test app should be the default and in Context")
	}
	if app.T() == nil || app.Handler() == nil {
		t.Errorf("T/Handler")
	}

	bare := NewApp(t, nil, Environment("local"), Bindings(func(c *container.Container) {
		container.Instance[greeter](c, englishGreeter{})
	}), Builder(func(b *foundation.Builder) { b.WithEnvLookup(noEnv) }))
	if bare.Environment() != "local" || Make[greeter](bare).Greet() != "hello" {
		t.Errorf("bare app env=%s", bare.Environment())
	}
}

func TestTimeTravel(t *stdtesting.T) {
	start := time.Date(2030, 1, 2, 3, 4, 5, 600, time.UTC)
	app := newTestApp(t, At(start))
	app.FreezeTime()
	app.Get("/now").AssertContent("2030-01-02T03:04:05Z")
	app.Travel(48 * time.Hour)
	app.Get("/now").AssertContent("2030-01-04T03:04:05Z")
	app.TravelTo(start.Add(time.Hour), func() {
		app.Get("/now").AssertContent("2030-01-02T04:04:05Z")
	})
	app.Get("/now").AssertContent("2030-01-04T03:04:05Z")
	app.TravelTo(start)
	if got := app.FreezeSecond(); got.Nanosecond() != 0 || !got.Equal(start.Truncate(time.Second)) {
		t.Errorf("FreezeSecond = %v", got)
	}
	app.TravelBack()
	if d := time.Since(app.Clock().Now()); d < 0 || d > time.Minute {
		t.Errorf("TravelBack left the clock at %v", app.Clock().Now())
	}
}

func TestResponseEdgeCases(t *stdtesting.T) {
	app := newTestApp(t)
	f := record(t)
	app.t = f

	pre := fakeResponse(f, app, 204, "")
	pre.Header().Set("Precognition-Success", "true")
	f.expectPass(t, func() { pre.AssertSuccessfulPrecognition() })
	f.expectFail(t, "Precognition-Success", func() { fakeResponse(f, app, 204, "").AssertSuccessfulPrecognition() })
	f.expectFail(t, "not empty", func() { fakeResponse(f, app, 204, "x").AssertNoContent() })
	f.expectPass(t, func() { fakeResponse(f, app, 200, "").AssertNoContent(200) })

	js := fakeResponse(f, app, 200, `{"a":[1,2]}`)
	js.rec.Flushed = true
	f.expectPass(t, func() {
		js.AssertStreamedJSONContent(map[string]any{"a": []int{1, 2}}).
			AssertExactJSONStructure([]any{"a"}).AssertJSONStructure()
	})
	if js.JSON() == nil || js.JSON("a.1") == nil {
		t.Errorf("JSON")
	}
	f.expectFail(t, "Invalid JSON", func() { fakeResponse(f, app, 200, "{").JSON() })
	var v map[string]any
	f.expectFail(t, "Invalid JSON", func() { fakeResponse(f, app, 200, "{").DecodeJSON(&v) })

	r := app.Get("/")
	f.expectFail(t, "not present", func() { r.AssertHeaderContains("X-Nope", "x") })
	f.expectFail(t, "but received 200", func() { r.AssertRedirectContains("x") })
	f.expectFail(t, "cannot be generated", func() { app.Get("/redirect").AssertRedirectToRoute("nope") })
	f.expectFail(t, "cannot be generated", func() { app.Get("/to-signed").AssertRedirectToSignedRoute("nope") })
	f.expectFail(t, "matches the route", func() { app.Get("/to-signed").AssertRedirectToSignedRoute("home") })
	f.expectFail(t, "not present", func() { r.AssertCookieExpired("x") })
	f.expectFail(t, "not present", func() { r.AssertCookieNotExpired("x") })
	f.expectPass(t, func() {
		app.PostJSON("/validate", nil).
			AssertJSONValidationErrors(map[string][]string{"name": {"required"}}).
			AssertJSONValidationErrors(map[string]any{"name": []string{"required"}}, "errors")
	})
	f.expectFail(t, "'email' => 'true'", func() { app.PostJSON("/validate", nil).AssertJSONValidationErrors(map[string]any{"email": true}) })
	f.expectFail(t, "No validation errors", func() { fakeResponse(f, app, 422, `{"errors":"x"}`).AssertJSONValidationErrors("a") })
	f.expectFail(t, "Invalid JSON", func() { fakeResponse(f, app, 422, `{`).AssertJSONMissingValidationErrors(nil) })
	f.expectPass(t, func() {
		fakeResponse(f, app, 422, `{"errors":{"a":"one"}}`).AssertJSONValidationErrors(map[string]string{"a": "one"})
	})
}
