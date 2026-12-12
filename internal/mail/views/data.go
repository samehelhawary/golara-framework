// Package views holds the Markdown mail components (the source
// framework's mail::button, mail::panel, mail::message, …) as Katana
// templates, registered under the "mail" namespace as
// mail::components.html.<name> and mail::components.text.<name>.
//
// Package mail renders a Markdown mailable twice, pointing <x-mail::…>
// at the HTML components and then at the text components (see
// view.WithNamespace); an application overrides a component with its own
// view components.mail.html.<name> or components.mail.text.<name>
// (resources/views/components/mail/html/button.katana.html), starting
// from a copy of the template in Sources.
package views

import (
	"context"
	"embed"
	"regexp"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/internal/mail/markdown"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/translation"
)

//go:generate go run ../../../cmd/golara gen views --namespace mail .

// Sources are the component templates (components/html/*.katana.html
// and components/text/*.katana.html), to copy into an application that
// overrides them.
//
//go:embed components
var Sources embed.FS

// App is what the components show of the application: its name and
// URL (the source framework's config('app.name') and config('app.url')),
// and the locale of the html lang attribute when the render has none.
type App struct {
	Name   string
	URL    string
	Locale string
	// Now is the clock of the footer's year; nil is time.Now.
	Now func() time.Time
}

type appKey struct{}

// WithApp returns ctx carrying the application details the components
// render.
func WithApp(ctx context.Context, a App) context.Context {
	return context.WithValue(ctx, appKey{}, a)
}

// AppFrom returns the application details ctx carries (see WithApp),
// with "Golara" as the name when none is set: what other framework mail
// views (such as the notifications email) show.
func AppFrom(ctx context.Context) App {
	a, _ := ctx.Value(appKey{}).(App)
	if a.Name == "" {
		a.Name = "Golara"
	}
	return a
}

func appOf(w *katana.Writer) App {
	a, _ := w.Context().Value(appKey{}).(App)
	if a.Name == "" {
		a.Name = "Golara"
	}
	return a
}

func appName(w *katana.Writer) string { return appOf(w).Name }

func appURL(w *katana.Writer) string { return appOf(w).URL }

// year is the footer's date('Y').
func year(w *katana.Writer) int {
	if now := appOf(w).Now; now != nil {
		return now().Year()
	}
	return time.Now().Year()
}

// locale is the html lang attribute: the locale of the render (see
// translation.WithLocale), else the application's, with "_" as "-".
func locale(w *katana.Writer) string {
	l, ok := translation.LocaleFrom(w.Context())
	if !ok || l == "" {
		l = appOf(w).Locale
	}
	if l == "" {
		l = "en"
	}
	return strings.ReplaceAll(l, "_", "-")
}

// Markdown converts Markdown to HTML as the source framework's
// Illuminate\Mail\Markdown::parse does.
func Markdown(src string) katana.HTML { return katana.HTML(markdown.Parse(src)) }

// markdownOf parses a slot's content.
func markdownOf(s katana.Slot) katana.HTML { return Markdown(s.String()) }

var tagPattern = regexp.MustCompile(`(?s)<!--.*?-->|<[a-zA-Z/!?][^>]*>`)

// StripTags removes HTML tags and comments, as PHP's strip_tags does for
// the text layout.
func StripTags(s string) string { return tagPattern.ReplaceAllString(s, "") }

func stripTags(s katana.Slot) katana.HTML { return katana.HTML(StripTags(s.String())) }
