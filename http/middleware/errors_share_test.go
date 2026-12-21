package middleware

import (
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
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
	if b := parseErrorBags(typed); b.First("a") != "x" {
		t.Errorf("typed: %v", b)
	}
	generic := map[string]any{
		"default": map[string]any{"a": []any{"x", 1, "y"}, "b": "z", "c": 5},
		"typed":   map[string][]string{"d": {"w"}},
		"bags":    ErrorBag{"e": {"v"}},
		"bad":     42,
	}
	b := parseErrorBags(generic)
	if got := b.Get("a"); !slices.Equal(got, []string{"x", "y"}) || b.First("b") != "z" || b.Has("c") {
		t.Errorf("generic default: %v", b["default"])
	}
	if b.Bag("typed").First("d") != "w" || b.Bag("bags").First("e") != "v" || b.Bag("bad").Any() || !b.HasBag("bad") {
		t.Errorf("generic bags: %v", b)
	}
	if parseErrorBags(b)["typed"] == nil || parseErrorBags("x") != nil {
		t.Error("ErrorBags or junk input")
	}
	if b.Count() != 3 || !b.Any() || b.First("missing") != "" {
		t.Errorf("count %d", b.Count())
	}
	if got := b["default"].All(); !slices.Equal(got, []string{"x", "y", "z"}) {
		t.Errorf("All: %v", got)
	}
}

// formView is a hand-written view using the helpers @csrf, @error,
// @session and old() compile to.
func formView(w *katana.Writer, _ struct{}) error {
	katana.CSRFField(w)
	if msg, ok := katana.ErrorMessage(w, "email"); ok {
		w.Raw("|")
		katana.Escape(w, msg)
	}
	if msg, ok := katana.ErrorMessage(w, "name", "login"); ok {
		w.Raw("|")
		katana.Escape(w, msg)
	}
	if v, ok := katana.Session(w, "status"); ok {
		w.Raw("|")
		katana.Escape(w, v)
	}
	w.Raw("|")
	katana.Escape(w, katana.Old(w, "email", "none"))
	return nil
}

func TestViewsReadRequestState(t *testing.T) {
	r := webRouter(sharedManager(), CSRFConfig{Skip: func(*http.Ctx) bool { return true }}, func(r *routing.Router) {
		r.Post("/save", func(c *http.Ctx) error {
			c.Session().Flash("status", "Saved")
			c.Session().FlashInput(map[string]any{"email": "a@b"})
			return routing.Redirect(c).To("/form").
				WithErrors(map[string][]string{"email": {"Bad email."}}).
				WithErrors(map[string][]string{"name": {"Taken."}}, "login").
				Send()
		})
		r.Get("/form", func(c *http.Ctx) error { return http.RenderView(c, 200, formView, struct{}{}) })
	})
	b := newBrowser()
	if res := b.do(r, "POST", "/save", ""); res.Code != 302 {
		t.Fatalf("save: %d %s", res.Code, res.Body)
	}
	body := b.do(r, "GET", "/form", "").Body.String()
	token := strings.TrimSuffix(strings.TrimPrefix(body, `<input type="hidden" name="_token" value="`), `" autocomplete="off">|Bad email.|Taken.|Saved|a@b`)
	if len(token) != 40 || strings.Contains(token, `"`) {
		t.Fatalf("body %q", body)
	}
	// The next request has no flashed state.
	if got := b.do(r, "GET", "/form", "").Body.String(); !strings.HasSuffix(got, `autocomplete="off">|none`) {
		t.Errorf("got %q", got)
	}
	if (ErrorBags{}).MessageBag("x") != nil {
		t.Error("a missing bag")
	}
}

// "files.*" finds the messages of files.0, files.1, ..., as @error and
// $errors->first() do in the source framework.
func TestErrorBagWildcards(t *testing.T) {
	b := ErrorBag{
		"files":   {"Send at most 3 files."},
		"files.1": {"The second file is too big."},
		"files.0": {"The first file is not a photo."},
		"name":    {"Tell us your name."},
	}
	if !b.Has("files.*") || b.Has("photos.*") || !b.Has("files") {
		t.Error("Has with a wildcard")
	}
	if got := b.First("files.*"); got != "The first file is not a photo." {
		t.Errorf("First(files.*) = %q", got)
	}
	if got := b.Get("files.*"); len(got) != 2 || got[1] != "The second file is too big." {
		t.Errorf("Get(files.*) = %q", got)
	}
	if got := b.Get("*"); len(got) != 4 {
		t.Errorf("Get(*) = %q", got)
	}
}
