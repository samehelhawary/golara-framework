package middleware

import (
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func serveHeaders(t *testing.T, mw http.Middleware, target string, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	http.StdHandler(mw(h), nil).ServeHTTP(w, httptest.NewRequest("GET", target, nil))
	return w
}

func TestSecurityHeadersDefaults(t *testing.T) {
	w := serveHeaders(t, SecurityHeaders(DefaultSecurityHeaders()), "https://example.com/", ok)
	for name, want := range map[string]string{
		"X-Content-Type-Options":     "nosniff",
		"X-Frame-Options":            "SAMEORIGIN",
		"Referrer-Policy":            "strict-origin-when-cross-origin",
		"Cross-Origin-Opener-Policy": "same-origin",
		"Content-Security-Policy":    "",
		"Permissions-Policy":         "",
		"Strict-Transport-Security":  "",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if w.Body.String() != "OK" {
		t.Errorf("body = %q", w.Body.String())
	}
}

func TestSecurityHeadersOptions(t *testing.T) {
	o := SecurityHeadersOptions{
		ContentSecurityPolicy:   "default-src 'self'",
		PermissionsPolicy:       "camera=()",
		StrictTransportSecurity: "max-age=31536000; includeSubDomains",
	}
	w := serveHeaders(t, SecurityHeaders(o), "https://example.com/", ok)
	if got := w.Header().Get("Content-Security-Policy"); got != "default-src 'self'" {
		t.Errorf("Content-Security-Policy = %q", got)
	}
	if got := w.Header().Get("Permissions-Policy"); got != "camera=()" {
		t.Errorf("Permissions-Policy = %q", got)
	}
	if got := w.Header().Get("Strict-Transport-Security"); got != "max-age=31536000; includeSubDomains" {
		t.Errorf("Strict-Transport-Security = %q", got)
	}
	if got := w.Header().Get("X-Frame-Options"); got != "" {
		t.Errorf("an empty option sent X-Frame-Options = %q", got)
	}
	// HSTS only over HTTPS: on plain HTTP it would be ignored at best.
	if got := serveHeaders(t, SecurityHeaders(o), "http://example.com/", ok).Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("Strict-Transport-Security over HTTP = %q", got)
	}
}

func TestSecurityHeadersHandlerOverrides(t *testing.T) {
	mw := SecurityHeaders(DefaultSecurityHeaders())
	framed := func(c *http.Ctx) error {
		c.W.Header().Del("X-Frame-Options")
		c.W.Header().Add("Referrer-Policy", "no-referrer")
		return c.String(200, "ok")
	}
	w := serveHeaders(t, mw, "/", framed)
	if _, ok := w.Header()["X-Frame-Options"]; ok {
		t.Error("the handler could not remove X-Frame-Options")
	}
	if got := w.Header().Values("Referrer-Policy"); len(got) != 2 {
		t.Errorf("Referrer-Policy = %q", got)
	}
	// The handler's Add did not change the values the next response gets.
	if got := serveHeaders(t, mw, "/", ok).Header().Values("Referrer-Policy"); len(got) != 1 || got[0] != "strict-origin-when-cross-origin" {
		t.Errorf("next response's Referrer-Policy = %q", got)
	}
}
