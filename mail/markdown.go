package mail

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"

	"github.com/yuin/goldmark"

	"github.com/samehelhawary/golara-framework/internal/mail/markdown"
	"github.com/samehelhawary/golara-framework/internal/mail/views"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/view"
)

//go:embed themes/default.css
var defaultTheme string

// ComponentsNamespace is the view namespace of the framework's mail
// components (mail::components.html.button, …).
const ComponentsNamespace = "mail"

// DefaultComponentPaths returns the view-name prefixes searched for an
// application's own mail components before the framework's: a view
// components.mail.html.button overrides <x-mail::button> in HTML (the
// source framework's resources/views/vendor/mail). It is a new slice on
// every call.
func DefaultComponentPaths() []string { return []string{"components.mail"} }

// App is what the mail components show of the application: its name and
// URL (the source framework's config('app.name') and config('app.url')),
// the locale of the html lang attribute when the render has none, and
// the clock of the footer's year (nil is time.Now).
type App = views.App

// Markdown renders Markdown mail (the source framework's
// Illuminate\Mail\Markdown): the template is rendered with the HTML
// components, converted to HTML and given the theme's CSS inline, and
// rendered again with the text components for the plain-text part.
type Markdown struct {
	mu     sync.RWMutex
	theme  string
	paths  []string
	themes map[string]string
	app    App
}

// MarkdownOptions configure a Markdown renderer.
type MarkdownOptions struct {
	// Theme is the default theme ("default").
	Theme string
	// Paths are view-name prefixes of the application's mail components
	// (DefaultComponentPaths when nil).
	Paths []string
	// App is what the components show of the application.
	App App
}

// NewMarkdown returns a Markdown renderer.
func NewMarkdown(o MarkdownOptions) *Markdown {
	if o.Theme == "" {
		o.Theme = "default"
	}
	if o.Paths == nil {
		o.Paths = DefaultComponentPaths()
	}
	return &Markdown{theme: o.Theme, paths: o.Paths, app: o.App, themes: map[string]string{"default": defaultTheme}}
}

// Theme returns the default theme.
func (md *Markdown) Theme() string {
	md.mu.RLock()
	defer md.mu.RUnlock()
	return md.theme
}

// SetTheme sets the default theme.
func (md *Markdown) SetTheme(theme string) {
	md.mu.Lock()
	md.theme = theme
	md.mu.Unlock()
}

// AddTheme registers a theme's CSS under name.
func (md *Markdown) AddTheme(name, css string) {
	md.mu.Lock()
	md.themes[name] = css
	md.mu.Unlock()
}

// LoadComponentsFrom sets the view-name prefixes of the application's
// mail components (the source framework's loadComponentsFrom).
func (md *Markdown) LoadComponentsFrom(paths ...string) {
	md.mu.Lock()
	md.paths = paths
	md.mu.Unlock()
}

func (md *Markdown) hints(kind string) []string {
	md.mu.RLock()
	defer md.mu.RUnlock()
	out := make([]string, 0, len(md.paths)+1)
	for _, p := range md.paths {
		out = append(out, strings.TrimSuffix(p, ".")+"."+kind+".")
	}
	return append(out, ComponentsNamespace+"::components."+kind+".")
}

func (md *Markdown) context(ctx context.Context, kind string) context.Context {
	md.mu.RLock()
	app := md.app
	md.mu.RUnlock()
	ctx = views.WithApp(ctx, app)
	return view.WithNamespace(ctx, ComponentsNamespace, md.hints(kind)...)
}

// Render renders t as Markdown mail HTML with the theme ("" for the
// default theme).
func (md *Markdown) Render(ctx context.Context, t Template, with map[string]any, theme string) (string, error) {
	body, err := renderTemplate(md.context(ctx, "html"), t, with)
	if err != nil {
		return "", err
	}
	// The source framework unescapes \[ left by its echo encoding.
	body = strings.ReplaceAll(body, `\[`, "[")
	css, err := md.themeCSS(ctx, theme)
	if err != nil {
		return "", err
	}
	return InlineCSS(body, css), nil
}

var blankLines = regexp.MustCompile(`[\r\n]{2,}`)

// RenderText renders t as Markdown mail plain text.
func (md *Markdown) RenderText(ctx context.Context, t Template, with map[string]any) (string, error) {
	body, err := renderTemplate(md.context(ctx, "text"), t, with)
	if err != nil {
		return "", err
	}
	return html.UnescapeString(blankLines.ReplaceAllString(body, "\n\n")), nil
}

// ErrUnknownTheme is returned (wrapped) for a theme that is neither
// registered nor a view.
var ErrUnknownTheme = errors.New("mail: unknown markdown theme")

// themeCSS returns the CSS of theme: a theme registered with AddTheme,
// else the view mail.<theme>, else the view <path>.html.themes.<theme>
// of a component path, else a view named theme when it holds "::".
func (md *Markdown) themeCSS(ctx context.Context, theme string) (string, error) {
	if theme == "" {
		theme = md.Theme()
	}
	md.mu.RLock()
	css, ok := md.themes[theme]
	paths := md.paths
	md.mu.RUnlock()
	if ok {
		return css, nil
	}
	names := []string{"mail." + theme}
	for _, p := range paths {
		names = append(names, strings.TrimSuffix(p, ".")+".html.themes."+theme)
	}
	if strings.Contains(theme, "::") {
		names = append(names, theme)
	}
	for _, n := range names {
		if view.Exists(n) {
			return renderTemplate(ctx, View(n), nil)
		}
	}
	return "", fmt.Errorf("%w: %s", ErrUnknownTheme, theme)
}

// Parse converts Markdown to HTML as the mail components do (the source
// framework's Markdown::parse).
func Parse(text string) katana.HTML { return katana.HTML(markdown.Parse(text)) }

// renderTemplate renders t to a string.
func renderTemplate(ctx context.Context, t Template, with map[string]any) (string, error) {
	if t.IsZero() {
		return "", nil
	}
	w := katana.Acquire(ctx)
	defer katana.Release(w)
	if err := t.render(w, with); err != nil {
		return "", err
	}
	if err := w.Err(); err != nil {
		return "", err
	}
	return w.String(), nil
}

// SetMarkdownExtensions adds goldmark extensions to the Markdown of mail
// (the source framework's mail.markdown.extensions); the table extension
// is always on.
func SetMarkdownExtensions(extensions ...goldmark.Extender) { markdown.Use(extensions...) }
