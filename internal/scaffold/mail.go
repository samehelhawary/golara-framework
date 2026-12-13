package scaffold

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

// viewFile is the template file of a dotted view name.
func (t Target) viewFile(view string) string {
	parts := strings.Split(strings.NewReplacer(`\`, ".", "/", ".").Replace(view), ".")
	parts[len(parts)-1] += ".katana.html"
	return t.ResourcePath(append([]string{"views"}, parts...)...)
}

// defaultMailView is the source framework's default view of a mailable or
// notification: mail.<kebab name>.
func defaultMailView(raw string) string {
	segs := strings.FieldsFunc(strings.ReplaceAll(trimName(raw), `\`, "/"), func(r rune) bool { return r == '/' })
	for i, s := range segs {
		segs[i] = str.Kebab(s)
	}
	return "mail." + strings.Join(segs, ".")
}

// optionView returns the view an optional-value option names (the default
// when given without a value), and whether it was given.
func optionView(io *console.IO, option string) (string, bool) {
	if !io.OptionGiven(option) {
		return "", false
	}
	if v := strings.TrimSpace(io.Option(option)); v != "" {
		return v, true
	}
	return defaultMailView(io.Argument("name")), true
}

// writeTemplate writes a view template unless it exists, which is only
// reported (the command still succeeds).
func (r *run) writeTemplate(typ, file, content string) error {
	if exists(file) {
		r.io.Components().Error(typ + " [" + file + "] already exists.")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil { //nolint:gosec // views are meant to be readable
		return err
	}
	r.io.Components().Info(typ + " [" + file + "] created successfully.")
	return nil
}

func mailCommand(b base) *genAfter {
	c := class{
		signature: `make:mail
			{name : The name of the mailable}
			{--f|force : Create the class even if the mailable already exists}
			{--markdown= : Create a new Markdown template for the mailable}
			{--view= : Create a new Katana template for the mailable}` + testOptions,
		description: "Create a new email class",
		typ:         "Mailable",
		dir:         fixed("app/mail"),
		test:        true,
		stub: func(r *run) string {
			if _, ok := optionView(r.io, "markdown"); ok {
				return "markdown-mail.go.stub"
			}
			if _, ok := optionView(r.io, "view"); ok {
				return "view-mail.go.stub"
			}
			return "mail.go.stub"
		},
		extra: func(r *run, n name, dir string) (map[string]string, error) {
			view, ok := optionView(r.io, "markdown")
			if !ok {
				view, _ = optionView(r.io, "view")
			}
			return map[string]string{
				"subject": str.Headline(n.Class), "view": view,
				// The name of the mailable for mail.Register, as
				// make:job names its job.
				"mailName": packageName(dir) + "." + n.Class,
			}, nil
		},
	}
	g := &gen{base: b, signature: c.signature, description: c.description, typ: c.typ}
	g.handle = func(r *run) error {
		if _, err := c.write(r); err != nil {
			return err
		}
		if view, ok := optionView(r.io, "markdown"); ok {
			return r.writeTemplate("Markdown view", r.t.viewFile(view), r.t.stub("markdown.katana.stub"))
		}
		if view, ok := optionView(r.io, "view"); ok {
			return r.writeTemplate("View", r.t.viewFile(view), r.t.stub("view.katana.stub"))
		}
		return nil
	}
	return &genAfter{gen: g, after: func(io *console.IO) error {
		if receivedOptions(io, "force", "markdown", "view", "test", "pest", "phpunit") {
			return nil
		}
		typ, err := io.Choice("Would you like to create a view?", []string{"markdown", "view", "none"}, "none")
		if err != nil {
			return err
		}
		if typ != "none" {
			io.SetOption(typ, "")
		}
		return nil
	}}
}

func notificationCommand(b base) *genAfter {
	c := class{
		signature: `make:notification
			{name : The name of the notification}
			{--f|force : Create the class even if the notification already exists}
			{--m|markdown= : Create a new Markdown template for the notification}` + testOptions,
		description: "Create a new notification class",
		typ:         "Notification",
		dir:         fixed("app/notifications"),
		test:        true,
		stub: func(r *run) string {
			if _, ok := optionView(r.io, "markdown"); ok {
				return "markdown-notification.go.stub"
			}
			return "notification.go.stub"
		},
		extra: func(r *run, _ name, _ string) (map[string]string, error) {
			view, _ := optionView(r.io, "markdown")
			return map[string]string{"view": view}, nil
		},
	}
	g := &gen{base: b, signature: c.signature, description: c.description, typ: c.typ}
	g.handle = func(r *run) error {
		if _, err := c.write(r); err != nil {
			return err
		}
		if view, ok := optionView(r.io, "markdown"); ok {
			file := r.t.viewFile(view)
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(file, []byte(r.t.stub("markdown.katana.stub")), 0o644); err != nil { //nolint:gosec // views are meant to be readable
				return err
			}
			r.io.Components().Info("Markdown [" + file + "] created successfully.")
		}
		return nil
	}
	return &genAfter{gen: g, after: func(io *console.IO) error {
		if receivedOptions(io, "force", "markdown", "test", "pest", "phpunit") {
			return nil
		}
		yes, err := io.Confirm("Would you like to create a markdown view?", false)
		if err != nil || !yes {
			return err
		}
		view, err := io.Ask("What should the markdown view be named?", defaultMailView(io.Argument("name")))
		if err != nil {
			return err
		}
		io.SetOption("markdown", strings.TrimSpace(view))
		return nil
	}}
}
