package middleware

import (
	stderrors "errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

func signedRouter(t *testing.T) (*routing.Router, routing.URL) {
	t.Helper()
	r := routing.New()
	g := routing.NewURLGenerator(r, routing.WithKeys("secret"), routing.WithRootURL("http://example.com"))
	r.SetURLGenerator(g)
	r.AliasMiddleware("signed", ValidateSignatureFactory(g, "fbclid"))
	r.Get("/abs", ok).As("abs").Middleware("signed")
	r.Get("/rel", ok).As("rel").Middleware("signed:relative")
	r.Get("/utm", ok).As("utm").Middleware("signed:utm")
	r.Get("/direct", ok).As("direct").Middleware(ValidateSignature(g, false))
	return r, g.For(nil)
}

func get(r *routing.Router, target string) int {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	return rec.Code
}

func TestValidateSignature(t *testing.T) {
	r, u := signedRouter(t)
	must := func(s string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	abs := must(u.SignedRoute("abs"))
	rel := must(u.SignedRoutePath("rel"))
	utm := must(u.SignedRoute("utm"))
	direct := must(u.SignedRoute("direct"))
	expired := must(u.TemporarySignedRoute("abs", time.Now().Add(-time.Minute)))

	cases := []struct {
		target string
		want   int
	}{
		{abs, 200},
		{"http://example.com/abs", 403},
		{abs + "&extra=1", 403},
		{abs + "&fbclid=1", 200}, // application-wide ignore
		{expired, 403},
		{"http://other.test" + rel, 200},
		{"http://example.com" + rel + "&x=1", 403},
		{utm + "&utm=1&fbclid=2", 200},
		{utm + "&other=1", 403},
		{direct, 200},
		{strings.Replace(direct, "signature=", "signature=0", 1), 403},
	}
	for _, tc := range cases {
		if got := get(r, tc.target); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.target, got, tc.want)
		}
	}
}

// The alias parameters choose relative checking and extra ignored query
// parameters, on top of the application-wide list ("g").
func TestValidateSignatureFactoryParams(t *testing.T) {
	r := routing.New()
	g := routing.NewURLGenerator(r, routing.WithKeys("secret"), routing.WithRootURL("http://example.com"))
	r.SetURLGenerator(g)
	r.AliasMiddleware("signed", ValidateSignatureFactory(g, "g"))
	for _, p := range []string{"", ":relative", ":relative,a", ":a,b", ":a,relative"} {
		r.Get("/r"+strings.NewReplacer(":", "", ",", "-").Replace(p), ok).As("r" + p).Middleware("signed" + p)
	}
	u := g.For(nil)
	sign := func(name string, relative bool) string {
		t.Helper()
		var s string
		var err error
		if relative {
			s, err = u.SignedRoutePath(name)
			s = "http://other.test" + s
		} else {
			s, err = u.SignedRoute(name)
		}
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	cases := []struct {
		name     string
		relative bool
		extra    string
		want     int
	}{
		{"r", false, "&g=1", 200},
		{"r", false, "&a=1", 403},
		{"r:relative", true, "&g=1", 200},
		{"r:relative", false, "", 403}, // absolute URL signed, checked as relative
		{"r:relative,a", true, "&a=1&g=1", 200},
		{"r:relative,a", true, "&b=1", 403},
		{"r:a,b", false, "&a=1&b=2&g=3", 200},
		{"r:a,b", false, "&c=1", 403},
		{"r:a,relative", false, "&relative=1&a=1", 200}, // relative only counts first
	}
	for _, tc := range cases {
		target := sign(tc.name, tc.relative) + tc.extra
		if got := get(r, target); got != tc.want {
			t.Errorf("%s %s: %d, want %d", tc.name, target, got, tc.want)
		}
	}
}

func TestValidateSignatureExpiredError(t *testing.T) {
	r, u := signedRouter(t)
	expired, err := u.TemporarySignedRoute("direct", time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	var got error
	r.SetErrorHandler(func(_ *http.Ctx, err error) { got = err })
	get(r, expired)
	if !stderrors.Is(got, routing.ErrSignatureExpired) || stderrors.Is(got, routing.ErrInvalidSignature) {
		t.Errorf("expired URL: %v", got)
	}
}
