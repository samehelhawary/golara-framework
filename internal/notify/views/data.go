// Package views holds the notifications email (the source framework's
// notifications::email view) as a Katana template, registered as
// notifications::email. It is Markdown mail: package notify renders it
// through the mail package's Markdown renderer, so <x-mail::…> resolves
// to the mail components.
//
// An application replaces it with its own view vendor.notifications.email
// (resources/views/vendor/notifications/email.katana.html, as the source
// framework's published view), starting from a copy of Sources.
package views

import (
	"embed"

	mailviews "github.com/samehelhawary/golara-framework/internal/mail/views"
	"github.com/samehelhawary/golara-framework/katana"
)

//go:generate go run ../../../cmd/golara gen views --namespace notifications .

// Sources is the email template (email.katana.html), to copy into an
// application that overrides it.
//
//go:embed email.katana.html
var Sources embed.FS

// appName is the source framework's config('app.name').
func appName(w *katana.Writer) string { return mailviews.AppFrom(w.Context()).Name }

// buttonColor is the action button color of a message level: success
// and error keep theirs, every other level is primary.
func buttonColor(level string) string {
	switch level {
	case "success", "error":
		return level
	}
	return "primary"
}
