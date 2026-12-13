package middleware

import (
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/translation"
)

func TestSetLocale(t *testing.T) {
	supported := []string{"en", "fr", "pt_BR", "zh-Hant"}
	fromCookie := func(c *http.Ctx) string {
		v, _ := c.Cookie("lang")
		return v
	}
	for _, tc := range []struct {
		name    string
		opts    LocaleOptions
		headers []string
		want    string // "" when the context carries no locale
	}{
		{name: "no header", opts: LocaleOptions{Supported: supported}},
		{name: "exact", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "fr"}, want: "fr"},
		{name: "quality order", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "de;q=0.9, en;q=0.5, fr;q=0.8"}, want: "fr"},
		{name: "first of equals", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "fr, en"}, want: "fr"},
		{name: "region falls back to language", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "fr-CA,fr;q=0.9"}, want: "fr"},
		{name: "supported spelling", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "PT-br"}, want: "pt_BR"},
		{name: "language finds its region", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "pt"}, want: "pt_BR"},
		{name: "subtags removed from the end", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "zh-Hant-TW"}, want: "zh-Hant"},
		{name: "unsupported", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "de, *;q=0.5"}},
		{name: "q=0 is refused", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "fr;q=0, en;q=0.1"}, want: "en"},
		{name: "path characters", opts: LocaleOptions{Supported: supported}, headers: []string{"Accept-Language", "../../etc"}},
		{name: "nothing supported", opts: LocaleOptions{}, headers: []string{"Accept-Language", "fr"}},
		{name: "resolver first", opts: LocaleOptions{Supported: supported, Resolve: fromCookie}, headers: []string{"Cookie", "lang=pt-BR", "Accept-Language", "fr"}, want: "pt_BR"},
		{name: "unsupported resolver falls to the header", opts: LocaleOptions{Supported: supported, Resolve: fromCookie}, headers: []string{"Cookie", "lang=de", "Accept-Language", "fr"}, want: "fr"},
		{name: "empty resolver falls to the header", opts: LocaleOptions{Supported: supported, Resolve: fromCookie}, headers: []string{"Accept-Language", "fr"}, want: "fr"},
		{name: "header ignored", opts: LocaleOptions{Supported: supported, IgnoreHeader: true}, headers: []string{"Accept-Language", "fr"}},
		{name: "header ignored, resolver kept", opts: LocaleOptions{Supported: supported, IgnoreHeader: true, Resolve: fromCookie}, headers: []string{"Cookie", "lang=fr", "Accept-Language", "en"}, want: "fr"},
	} {
		got := "unset"
		rec := run(t, SetLocale(tc.opts), func(c *http.Ctx) error {
			got, _ = translation.LocaleFrom(c)
			if viaRequest, _ := translation.LocaleFrom(c.Context()); viaRequest != got {
				t.Errorf("%s: Ctx gives %q, its request context %q", tc.name, got, viaRequest)
			}
			return c.String(200, "OK")
		}, req("GET", "http://localhost/", tc.headers...))
		if got != tc.want || rec.Code != 200 {
			t.Errorf("%s: locale %q (status %d), want %q", tc.name, got, rec.Code, tc.want)
		}
	}
}

func TestAcceptLanguages(t *testing.T) {
	got := acceptLanguages([]string{"fr-CH, fr;q=0.9, en;q=0.8, de;q=bad, , *;q=0.5", "ar;q=0.95, he;q=0"})
	if want := []string{"fr-CH", "de", "ar", "fr", "en", "*"}; !slices.Equal(got, want) {
		t.Errorf("acceptLanguages = %v, want %v", got, want)
	}
}
