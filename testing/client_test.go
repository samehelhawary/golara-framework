package testing

import (
	"context"
	"io"
	stdhttp "net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type ctxKey struct{}

func echoRoutes(r *routing.Router) {
	echo := func(c *http.Ctx) error {
		body, _ := io.ReadAll(c.R.Body)
		v, _ := c.Context().Value(ctxKey{}).(string)
		cookies := []string{}
		for _, ck := range c.R.Cookies() {
			cookies = append(cookies, ck.Name)
		}
		return c.JSON(200, map[string]any{
			"method":  c.R.Method,
			"query":   c.R.URL.RawQuery,
			"type":    c.R.Header.Get("Content-Type"),
			"accept":  c.R.Header.Get("Accept"),
			"body":    string(body),
			"ctx":     v,
			"scheme":  c.R.URL.Scheme,
			"tls":     c.R.TLS != nil,
			"x":       c.R.Header.Get("X-Forwarded-Thing"),
			"hook":    c.R.Header.Get("X-Hook"),
			"cookies": strings.Join(cookies, ","),
		})
	}
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		r.Match([]string{m}, "/echo", echo)
	}
	r.Get("/temp", func(c *http.Ctx) error { return c.Redirect(307, "/echo") })
	r.Post("/temp", func(c *http.Ctx) error { return c.Redirect(307, "/echo") })
	r.Get("/loop", func(c *http.Ctx) error { return c.Redirect(302, "/loop") })
}

func echoApp(t *stdtesting.T) *App {
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(echoRoutes)
	}, Config("app.key", testKey))
}

func TestClientMethodsAndBodies(t *stdtesting.T) {
	app := echoApp(t)
	cases := []struct {
		r            *Response
		method, body string
	}{
		{app.Put("/echo", url.Values{"a": {"1"}}), "PUT", "a=1"},
		{app.Patch("/echo", map[string]string{"b": "2"}), "PATCH", "b=2"},
		{app.PatchJSON("/echo", map[string]any{"c": 3}), "PATCH", `{"c":3}`},
		{app.Delete("/echo", map[string]any{"flag": true, "off": false, "nil": nil}), "DELETE", "flag=1&nil=&off=0"},
		{app.DeleteJSON("/echo", []byte(`[1]`)), "DELETE", "[1]"},
		{app.Options("/echo", nil), "OPTIONS", ""},
		{app.OptionsJSON("/echo", nil), "OPTIONS", ""},
		{app.Post("/echo", struct {
			Name string `json:"name"`
		}{"x"}), "POST", "name=x"},
		{app.Post("/echo", map[string]any{"tags": []string{"a", "b"}}), "POST", "tags%5B%5D=a&tags%5B%5D=b"},
	}
	for _, c := range cases {
		c.r.AssertOk().AssertJSONPath("method", c.method).AssertJSONPath("body", c.body)
	}
	app.Get("/echo?x=1", map[string]string{"Accept": "text/html"}).AssertJSONPath("accept", "text/html")
	app.Call("GET", "/echo?x=1", map[string]any{"y": 2}, nil).AssertJSONPath("query", "x=1&y=2")
	app.Call("GET", "/echo", map[string]any{"y": 2}, nil).AssertJSONPath("query", "y=2")
	app.Head("/echo").AssertOk()
	app.JSON("POST", "/echo", map[string]any{"a": 1}, map[string]string{"Accept": "text/plain"}).AssertJSONPath("accept", "text/plain")
	if app.Head("/echo").Content() != "" || app.Get("/echo").Body() == nil || app.Get("/echo").Request() == nil {
		t.Errorf("accessors")
	}
}

func TestClientMultipartNesting(t *stdtesting.T) {
	app := echoApp(t)
	file := FakeFile("notes.txt", []byte("hello"), "text/plain")
	r := app.Post("/echo", map[string]any{
		"title": "x",
		"docs":  []*File{file, FakeFile("b.txt", []byte("b"))},
		"meta":  map[string]any{"cover": file, "alt": "y"},
	})
	r.AssertOk().AssertJSONPath("type", func(v any) bool { return strings.HasPrefix(v.(string), "multipart/form-data") })
	body := r.JSON("body").(string)
	for _, want := range []string{`name="docs[]"; filename="notes.txt"`, `name="meta[cover]"`, `name="meta[alt]"`, "hello"} {
		if !strings.Contains(body, want) {
			t.Errorf("multipart body lacks %q", want)
		}
	}

	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f := FileFromPath(t, path); f.Name != "a.txt" || string(f.Content) != "abc" {
		t.Errorf("FileFromPath = %+v", f)
	}
	if f := FileFromPath(t, path, "renamed.txt"); f.Name != "renamed.txt" {
		t.Errorf("FileFromPath name = %s", f.Name)
	}
	rec := record(t)
	if FileFromPath(rec, filepath.Join(t.TempDir(), "missing")) != nil || len(rec.take()) != 1 {
		t.Errorf("FileFromPath on a missing file should fail")
	}
}

func TestClientStateOptions(t *stdtesting.T) {
	app := echoApp(t)
	app.WithHeaders(map[string]string{"X-A": "1", "X-B": "2"}).WithoutHeaders("X-A", "X-B")
	app.WithContext(func(ctx context.Context) context.Context { return context.WithValue(ctx, ctxKey{}, "v") }).
		BeforeEachRequest(func(r *stdhttp.Request) { r.Header.Set("X-Hook", "yes") }).
		WithServerVariables(map[string]string{"HTTPS": "on", "HTTP_X_FORWARDED_THING": "t"})
	app.Get("/echo").AssertJSONPath("ctx", "v").AssertJSONPath("hook", "yes").
		AssertJSONPath("scheme", "https").AssertJSONPath("tls", true).AssertJSONPath("x", "t")

	// JSON requests send cookies only WithCredentials.
	app.WithCookies(map[string]string{"a": "1"}).WithUnencryptedCookies(map[string]string{"b": "2"})
	app.GetJSON("/echo").AssertJSONPath("cookies", "")
	app.Get("/echo").AssertJSONPath("cookies", "a,b")
	app.WithCredentials().GetJSON("/echo").AssertJSONPath("cookies", "a,b")
	app.WithoutCookieEncryption().WithCookieEncryption()

	// 307 keeps the method and body.
	app.FollowingRedirects()
	app.Post("/temp", map[string]string{"k": "v"}).AssertJSONPath("method", "POST").AssertJSONPath("body", "k=v")

	rec := record(t)
	app.t = rec
	app.Get("/loop")
	if got := rec.take(); len(got) != 1 || !strings.Contains(got[0], "more than 10 redirects") {
		t.Errorf("redirect loop: %q", got)
	}
}

func TestClientFailures(t *stdtesting.T) {
	app := echoApp(t)
	rec := record(t)
	app.t = rec
	if app.PostJSON("/echo", func() {}) != nil {
		t.Errorf("an unencodable JSON body should fail")
	}
	if app.Post("/echo", 42) != nil {
		t.Errorf("a non-object form body should fail")
	}
	if app.Get("/echo", nil) == nil {
		t.Errorf("nil headers")
	}
	if app.Call("GET", "/echo", func() {}, nil) != nil {
		t.Errorf("an unencodable query should fail")
	}
	if len(rec.take()) != 3 {
		t.Errorf("expected three failures")
	}
	r := app.Get("/echo")
	r.Dump().DumpHeaders()
	if !strings.Contains(r.headerDump(), "Content-Type: application/json") {
		t.Errorf("headerDump = %q", r.headerDump())
	}

	// Without an app key cookies go as they are.
	bare := NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(echoRoutes)
	}, Config("app.url", "https://example.test/"))
	bare.WithCookie("a", "plain").Get("/echo").AssertJSONPath("cookies", "a").AssertJSONPath("scheme", "https")
	if _, ok := decryptCookie(nil, "a", "x"); ok {
		t.Errorf("decrypt without an encrypter")
	}
	if _, ok := decryptCookie(app.encrypter(), "a", "not-encrypted"); ok {
		t.Errorf("decrypt garbage")
	}
}
