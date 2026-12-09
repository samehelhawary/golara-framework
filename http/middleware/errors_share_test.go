package middleware

import (
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

func TestShareErrorsFromSessionAcrossRedirect(t *testing.T) {
	r := webRouter(sharedManager(), CSRFConfig{Skip: func(*http.Ctx) bool { return true }}, func(r *routing.Router) {
		r.Post("/save", func(c *http.Ctx) error {
			return routing.Redirect(c).To("/form").
				WithErrors(map[string][]string{"email": {"The email is required.", "Bad email."}}).
				WithErrors(map[string][]string{"name": {"Taken."}}, "login").
				Send()
		})
		r.Get("/form", func(c *http.Ctx) error {
			e := Errors(c)
			return c.String(200, strings.Join([]string{
				e.First("email"), e.Bag("login").First("name"),
				strings.Join(e.Get("email"), "|"),
			}, ";"))
		})
	})
	b := newBrowser()
	if res := b.do(r, "POST", "/save", ""); res.Code != 302 {
		t.Fatalf("save: %d %s", res.Code, res.Body)
	}
	res := b.do(r, "GET", "/form", "")
	if want := "The email is required.;Taken.;The email is required.|Bad email."; res.Body.String() != want {
		t.Fatalf("got %q", res.Body)
	}
	// Flash data is gone on the following request.
	if res := b.do(r, "GET", "/form", ""); res.Body.String() != ";;" {
		t.Errorf("errors survived: %q", res.Body)
	}
}

func TestErrorsWithoutMiddlewareOrSession(t *testing.T) {
	run(t, ShareErrorsFromSession(), func(c *http.Ctx) error {
		if e := Errors(c); e == nil || e.Any() || e.HasBag("default") {
			t.Errorf("errors: %v", e)
		}
		return nil
	}, req("GET", "/"))
	run(t, func(next http.Handler) http.Handler { return next }, func(c *http.Ctx) error {
		if Errors(c) == nil {
			t.Error("nil without middleware")
		}
		return nil
	}, req("GET", "/"))
}

func TestParseErrorBags(t *testing.T) {
	typed := map[string]map[string][]string{"default": {"a": {"x"}}}
	if b := ParseErrorBags(typed); b.First("a") != "x" {
		t.Errorf("typed: %v", b)
	}
	generic := map[string]any{
		"default": map[string]any{"a": []any{"x", 1, "y"}, "b": "z", "c": 5},
		"typed":   map[string][]string{"d": {"w"}},
		"bags":    ErrorBag{"e": {"v"}},
		"bad":     42,
	}
	b := ParseErrorBags(generic)
	if got := b.Get("a"); !slices.Equal(got, []string{"x", "y"}) || b.First("b") != "z" || b.Has("c") {
		t.Errorf("generic default: %v", b["default"])
	}
	if b.Bag("typed").First("d") != "w" || b.Bag("bags").First("e") != "v" || b.Bag("bad").Any() || !b.HasBag("bad") {
		t.Errorf("generic bags: %v", b)
	}
	if ParseErrorBags(b)["typed"] == nil || ParseErrorBags("x") != nil {
		t.Error("ErrorBags or junk input")
	}
	if b.Count() != 3 || !b.Any() || b.First("missing") != "" {
		t.Errorf("count %d", b.Count())
	}
	if got := b["default"].All(); !slices.Equal(got, []string{"x", "y", "z"}) {
		t.Errorf("All: %v", got)
	}
}
