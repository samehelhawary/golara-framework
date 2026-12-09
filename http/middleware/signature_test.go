package middleware

import (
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

type stubChecker struct{ got []any }

func (s *stubChecker) HasValidSignature(_ *http.Ctx, absolute bool, ignore ...string) bool {
	s.got = []any{absolute, strings.Join(ignore, ",")}
	return true
}

func TestValidateSignatureFactoryParams(t *testing.T) {
	s := &stubChecker{}
	f := ValidateSignatureFactory(s, "g")
	for params, want := range map[string][]any{
		"":           {true, "g"},
		"relative":   {false, "g"},
		"relative,a": {false, "a,g"},
		"a,b":        {true, "a,b,g"},
		"a,relative": {true, "a,relative,g"},
	} {
		var p []string
		if params != "" {
			p = strings.Split(params, ",")
		}
		run(t, f(p), ok, req("GET", "/"))
		if s.got[0] != want[0] || s.got[1] != want[1] {
			t.Errorf("%q: %v, want %v", params, s.got, want)
		}
	}
}
