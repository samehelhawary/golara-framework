package middleware

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/translation"
)

// LocaleOptions configures SetLocale.
type LocaleOptions struct {
	// Supported lists the locales the application translates into ("en",
	// "fr", "pt_BR"). A request only ever gets one of them, spelled as it
	// is here: the locale becomes part of a language file's name.
	Supported []string
	// Resolve, when set, names the locale the request asks for: from a
	// cookie, the session, a route parameter or the user. It runs before
	// the Accept-Language header; "" or a locale that is not supported
	// leaves the choice to the header.
	Resolve func(c *http.Ctx) string
	// IgnoreHeader turns the Accept-Language negotiation off, so only
	// Resolve chooses.
	IgnoreHeader bool
}

// SetLocale sets the locale of the request, the per-request form of the
// source framework's App::setLocale: the application's translator is
// shared by every request, so the locale travels in the request's context
// (translation.WithLocale). Handlers, views (@lang, __(), trans_choice())
// and validation messages that receive the request's context translate
// into it.
//
// The locale is the one named by opts.Resolve, else the best match of the
// Accept-Language header, in both cases only when opts.Supported lists it.
// "fr-CA" matches a supported "fr_CA" or "fr-ca", then "fr"; "fr" also
// matches a supported regional form such as "fr_CA" when "fr" itself is
// not listed. Without a match the request keeps the context it came with,
// so translations use the translator's default locale.
func SetLocale(opts LocaleOptions) http.Middleware {
	supported := make([]supportedLocale, 0, len(opts.Supported))
	for _, l := range opts.Supported {
		if l = strings.TrimSpace(l); l != "" {
			supported = append(supported, supportedLocale{name: l, tag: localeTag(l)})
		}
	}
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if locale, ok := requestLocale(c, &opts, supported); ok {
				c.R = c.R.WithContext(translation.WithLocale(c.R.Context(), locale))
			}
			return next(c)
		}
	}
}

type supportedLocale struct{ name, tag string }

func requestLocale(c *http.Ctx, opts *LocaleOptions, supported []supportedLocale) (string, bool) {
	if opts.Resolve != nil {
		if l, ok := matchLocale(supported, opts.Resolve(c)); ok {
			return l, true
		}
	}
	if opts.IgnoreHeader {
		return "", false
	}
	for _, want := range acceptLanguages(c.R.Header.Values("Accept-Language")) {
		if l, ok := matchLocale(supported, want); ok {
			return l, true
		}
	}
	return "", false
}

// localeTag folds a locale for comparison: lower case, "-" between subtags.
func localeTag(locale string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
}

// matchLocale returns the supported locale for want: the same tag, else
// want with its last subtags removed ("zh-Hant-TW", "zh-Hant", "zh"), else
// the first supported locale of the same language.
func matchLocale(supported []supportedLocale, want string) (string, bool) {
	tag := localeTag(want)
	if tag == "" || tag == "*" {
		return "", false
	}
	for t := tag; ; {
		for _, s := range supported {
			if s.tag == t {
				return s.name, true
			}
		}
		i := strings.LastIndexByte(t, '-')
		if i < 0 {
			break
		}
		t = t[:i]
	}
	lang, _, _ := strings.Cut(tag, "-")
	for _, s := range supported {
		if l, _, _ := strings.Cut(s.tag, "-"); l == lang {
			return s.name, true
		}
	}
	return "", false
}

// acceptLanguages returns the language ranges of Accept-Language headers,
// ordered by quality (highest first, original order for ties). Ranges with
// q=0 are dropped.
func acceptLanguages(headers []string) []string {
	type entry struct {
		tag string
		q   float64
	}
	var entries []entry
	for _, h := range headers {
		for part := range strings.SplitSeq(h, ",") {
			fields := strings.Split(part, ";")
			tag := strings.TrimSpace(fields[0])
			if tag == "" {
				continue
			}
			q := 1.0
			for _, f := range fields[1:] {
				k, v, ok := strings.Cut(strings.TrimSpace(f), "=")
				if ok && strings.TrimSpace(k) == "q" {
					if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
						q = n
					}
				}
			}
			if q > 0 {
				entries = append(entries, entry{tag, q})
			}
		}
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(b.q, a.q) })
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.tag
	}
	return out
}
