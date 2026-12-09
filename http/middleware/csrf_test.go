package middleware

import (
	"net/url"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

func csrfRouter(cfg CSRFConfig) *routing.Router {
	return webRouter(sharedManager(), cfg, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error { return c.String(200, CSRFToken(c)) })
		r.Post("/submit", ok)
		r.Post("/hooks/github", ok)
		r.Post("/login", func(c *http.Ctx) error { c.Session().RegenerateToken(); return nil })
	})
}

// csrfSession starts a session and returns the browser and its token.
func csrfSession(t *testing.T, r *routing.Router) (*browser, string) {
	t.Helper()
	b := newBrowser()
	res := b.do(r, "GET", "/", "")
	token := res.Body.String()
	if len(token) != 40 {
		t.Fatalf("token %q", token)
	}
	ck := cookieNamed(res, XSRFCookie)
	if ck == nil || ck.HttpOnly || decryptCookie(t, XSRFCookie, ck.Value) != token {
		t.Fatalf("XSRF cookie: %+v", ck)
	}
	if want := epoch.Add(120 * 60e9); !ck.Expires.Equal(want) {
		t.Errorf("XSRF expires %v", ck.Expires)
	}
	return b, token
}

func TestCSRFTokenSources(t *testing.T) {
	r := csrfRouter(CSRFConfig{})
	b, token := csrfSession(t, r)
	xsrf, _ := url.QueryUnescape(b.jar[XSRFCookie])
	cases := []struct {
		name    string
		body    string
		headers []string
		want    int
	}{
		{"none", "", nil, 419},
		{"form", "_token=" + token, nil, 200},
		{"wrong form", "_token=nope", nil, 419},
		{"header", "", []string{"X-CSRF-TOKEN", token}, 200},
		{"xsrf header", "", []string{"X-XSRF-TOKEN", xsrf}, 200},
		{"escaped xsrf header", "", []string{"X-XSRF-TOKEN", b.jar[XSRFCookie]}, 200},
		{"bad xsrf header", "", []string{"X-XSRF-TOKEN", "garbage"}, 419},
		{"cross-site", "", []string{"Sec-Fetch-Site", "cross-site"}, 419},
		{"same-site", "", []string{"Sec-Fetch-Site", "same-site"}, 419},
		{"same-origin", "", []string{"Sec-Fetch-Site", "same-origin"}, 200},
	}
	for _, tc := range cases {
		if res := b.do(r, "POST", "/submit", tc.body, tc.headers...); res.Code != tc.want {
			t.Errorf("%s: %d %s", tc.name, res.Code, res.Body)
		}
	}
	if res := b.do(r, "POST", "/submit", ""); res.Body.String() != "CSRF token mismatch." {
		t.Errorf("message %q", res.Body)
	}
	// Without a session cookie the token of a new session never matches.
	if res := newBrowser().do(r, "POST", "/submit", "_token="+token); res.Code != 419 {
		t.Errorf("fresh browser: %d", res.Code)
	}
}

func TestCSRFRegeneratedTokenIsSent(t *testing.T) {
	r := csrfRouter(CSRFConfig{})
	b, token := csrfSession(t, r)
	res := b.do(r, "POST", "/login", "_token="+token)
	if res.Code != 200 {
		t.Fatalf("login %d", res.Code)
	}
	next := decryptCookie(t, XSRFCookie, cookieNamed(res, XSRFCookie).Value)
	if next == token {
		t.Fatal("XSRF cookie still has the old token")
	}
	if res := b.do(r, "POST", "/submit", "_token="+next); res.Code != 200 {
		t.Errorf("new token: %d", res.Code)
	}
}

func TestCSRFOptions(t *testing.T) {
	r := csrfRouter(CSRFConfig{Except: []string{"/hooks/*"}, AllowSameSite: true, DisableCookie: true})
	b := newBrowser()
	if res := b.do(r, "GET", "/", ""); cookieNamed(res, XSRFCookie) != nil {
		t.Error("cookie sent while disabled")
	}
	if res := b.do(r, "POST", "/hooks/github", ""); res.Code != 200 {
		t.Errorf("excepted path: %d", res.Code)
	}
	if res := b.do(r, "POST", "/submit", "", "Sec-Fetch-Site", "same-site"); res.Code != 200 {
		t.Errorf("same-site allowed: %d", res.Code)
	}
	for _, m := range []string{"HEAD", "OPTIONS"} {
		if res := b.do(r, m, "/submit", ""); res.Code == 419 {
			t.Errorf("%s verified", m)
		}
	}

	skip := csrfRouter(CSRFConfig{Skip: func(*http.Ctx) bool { return true }})
	if res := newBrowser().do(skip, "POST", "/submit", ""); res.Code != 200 {
		t.Errorf("skip: %d", res.Code)
	}

	origin := csrfRouter(CSRFConfig{OriginOnly: true})
	ob := newBrowser()
	if res := ob.do(origin, "GET", "/", ""); cookieNamed(res, XSRFCookie) != nil {
		t.Error("origin-only mode sends no cookie")
	}
	res := ob.do(origin, "POST", "/submit", "", "Sec-Fetch-Site", "cross-site")
	if res.Code != 403 || res.Body.String() != "Origin mismatch." {
		t.Errorf("origin-only cross-site: %d %s", res.Code, res.Body)
	}
	if res := ob.do(origin, "POST", "/submit", "", "Sec-Fetch-Site", "same-origin"); res.Code != 200 {
		t.Errorf("origin-only same-origin: %d", res.Code)
	}
}

func TestCSRFWithoutSession(t *testing.T) {
	m := PreventRequestForgery(testEnc(), CSRFConfig{})
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "QUERY"} {
		if res := run(t, m, ok, req(method, "/", "X-CSRF-TOKEN", "x")); res.Code != 419 {
			t.Errorf("%s: %d", method, res.Code)
		}
	}
	oo := PreventRequestForgery(testEnc(), CSRFConfig{OriginOnly: true})
	if res := run(t, oo, ok, req("POST", "/")); res.Code != 403 {
		t.Errorf("origin-only without Sec-Fetch-Site: %d", res.Code)
	}
	res := run(t, m, func(c *http.Ctx) error { return c.String(200, CSRFToken(c)) }, req("GET", "/"))
	if res.Code != 200 || res.Body.String() != "" || cookieNamed(res, XSRFCookie) != nil {
		t.Errorf("GET: %d %q %v", res.Code, res.Body, res.Header())
	}
}

func TestCSRFSerializedCookie(t *testing.T) {
	enc := testEnc()
	mgr := sharedManager()
	r := routing.New()
	r.Use(
		EncryptCookies(enc, EncryptCookiesOptions{Serialize: []string{XSRFCookie}}),
		StartSession(mgr),
		PreventRequestForgery(enc, CSRFConfig{Session: mgr.Config(), SerializedCookie: true}),
	)
	r.Get("/", ok)
	r.Post("/submit", ok)
	b := newBrowser()
	b.do(r, "GET", "/", "")
	if res := b.do(r, "POST", "/submit", "", "X-XSRF-TOKEN", b.jar[XSRFCookie]); res.Code != 200 {
		t.Fatalf("serialized XSRF header: %d", res.Code)
	}
}
