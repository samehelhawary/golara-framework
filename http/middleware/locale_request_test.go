package middleware_test

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/translation"
	"github.com/samehelhawary/golara-framework/validation"
)

// The locale SetLocale chooses reaches everything that translates with
// the request: handlers, views and validation messages. The translator is
// shared, so two requests in different locales do not affect each other.
func TestSetLocaleReachesViewsAndValidation(t *testing.T) {
	lang := fstest.MapFS{
		"en/messages.json":   {Data: []byte(`{"hello": "Hello", "apples": "one apple|:count apples"}`)},
		"fr/messages.json":   {Data: []byte(`{"hello": "Bonjour", "apples": "une pomme|:count pommes"}`)},
		"fr/validation.json": {Data: []byte(`{"required": "Le champ :attribute est obligatoire."}`)},
	}
	tr := translation.MustNew(translation.NewFileLoader(translation.DefaultLang(), lang), "en", translation.WithFallback("en"))
	prev := translation.SetDefault(tr)
	t.Cleanup(func() { translation.SetDefault(prev) })

	r := routing.New()
	r.Use(func(next http.Handler) http.Handler { // the kernel's error rendering
		return func(c *http.Ctx) error {
			if err := next(c); err != nil {
				http.RenderError(c, nil, err, http.RenderOptions{})
			}
			return nil
		}
	})
	r.Use(middleware.SetLocale(middleware.LocaleOptions{Supported: []string{"en", "fr"}}))
	r.Get("/text", func(c *http.Ctx) error {
		return c.String(200, translation.T(c, "messages.hello"))
	})
	// What a compiled view runs for @lang("messages.hello") and
	// {{ trans_choice("messages.apples", 3) }}.
	r.Get("/view", func(c *http.Ctx) error {
		return http.RenderView(c, 200, func(w *katana.Writer, n int) error {
			katana.Unescaped(w, translation.T(w.Context(), "messages.hello"))
			w.Raw(" ")
			katana.Unescaped(w, translation.Choice(w.Context(), "messages.apples", n))
			return nil
		}, 3)
	})
	r.Get("/validate", func(c *http.Ctx) error {
		if _, err := validation.ValidateRequest(c, validation.Rules{"name": "required"}); err != nil {
			return err
		}
		return c.String(200, "valid")
	})
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ target, accept, want string }{
		{"/text", "fr", "Bonjour"},
		{"/text", "", "Hello"},
		{"/text", "de", "Hello"},
		{"/view", "fr-FR,fr;q=0.9,en;q=0.8", "Bonjour 3 pommes"},
		{"/view", "en", "Hello 3 apples"},
	} {
		var headers []string
		if tc.accept != "" {
			headers = []string{"Accept-Language", tc.accept}
		}
		if w := serve(r, tc.target, headers...); w.Code != 200 || strings.TrimSpace(w.Body.String()) != tc.want {
			t.Errorf("%s (Accept-Language %q) = %d %q, want %q", tc.target, tc.accept, w.Code, w.Body.String(), tc.want)
		}
	}

	for accept, want := range map[string]string{
		"fr": "Le champ name est obligatoire.",
		"en": "The name field is required.",
	} {
		w := serve(r, "/validate", "Accept", "application/json", "Accept-Language", accept)
		var body struct {
			Message string
			Errors  map[string][]string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 422 {
			t.Fatalf("/validate (%s) = %d %q: %v", accept, w.Code, w.Body.String(), err)
		}
		if got := body.Errors["name"]; len(got) != 1 || got[0] != want || body.Message != want {
			t.Errorf("/validate (%s) = %q, errors %v, want %q", accept, body.Message, got, want)
		}
	}
	if tr.Locale() != "en" {
		t.Errorf("the translator's own locale changed to %q", tr.Locale())
	}
}
