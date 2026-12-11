package mail

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/mail/views"
)

// MarkdownParserTest::markdownDataProvider.
func TestParse(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"[Laravel](https://laravel.com)", `<p><a href="https://laravel.com">Laravel</a></p>`},
		{`\[Laravel](https://laravel.com)`, `<p>[Laravel](https://laravel.com)</p>`},
		{"![Welcome to Laravel](https://laravel.com/assets/img/welcome/background.svg)", `<p><img src="https://laravel.com/assets/img/welcome/background.svg" alt="Welcome to Laravel" /></p>`},
		{`!\[Welcome to Laravel](https://laravel.com/assets/img/welcome/background.svg)`, `<p>![Welcome to Laravel](https://laravel.com/assets/img/welcome/background.svg)</p>`},
		{"Visit https://laravel.com/docs to browse the documentation", `<p>Visit https://laravel.com/docs to browse the documentation</p>`},
		{"Visit <https://laravel.com/docs> to browse the documentation", `<p>Visit <a href="https://laravel.com/docs">https://laravel.com/docs</a> to browse the documentation</p>`},
		{"Visit <span>https://laravel.com/docs</span> to browse the documentation", `<p>Visit <span>https://laravel.com/docs</span> to browse the documentation</p>`},
		{"[x](javascript:alert(1))", `<p><a href="">x</a></p>`},
	} {
		if got := strings.TrimSpace(string(Parse(c.in))); got != c.want {
			t.Errorf("Parse(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func testMarkdown() *Markdown {
	return NewMarkdown(MarkdownOptions{App: views.App{Name: "Golara", URL: "http://localhost"}})
}

// SendingMarkdownMailTest::testMailIsSent: the components, the theme
// inline and the text form.
func TestMarkdownRender(t *testing.T) {
	md := testMarkdown()
	ctx := context.Background()
	html, err := md.Render(ctx, View("mail.basic"), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<h1 style="color: #18181b; font-size: 18px;`,
		`class="button button-success"`,
		`background-color: #16a34a;`,
		`<p style="line-height: 1.5em;`,
		`<strong style=`,
		`&amp; <i style=`,
		`>Panel content</p>`,
		`<th align="center" style=`,
		`© `,
		`Golara. All rights reserved.</p>`,
		`<a href="http://localhost" style=`,
		`Trouble clicking? Use <a href="https://example.com/orders/1"`,
		"@media only screen and (max-width: 600px)",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML lacks %q", want)
		}
	}
	if strings.Contains(html, "\n        'Apple") {
		t.Error("CSS white space must be collapsed")
	}
	text, err := md.RenderText(ctx, View("mail.basic"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Golara\n\n# Hello Taylor", "My basic content with **bold** & tags.", "View Order: https://example.com/orders/1", "| Col 2 is      | Centered      | $10      |", "Trouble clicking? Use [this link](https://example.com/orders/1).", "Golara. All rights reserved."} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "\n\n\n") || strings.Contains(text, "<") {
		t.Errorf("text has blank runs or tags:\n%s", text)
	}
}

// Markdown::loadComponentsFrom / vendor/mail overrides; testTheme.
func TestMarkdownOverridesAndThemes(t *testing.T) {
	ctx := context.Background()
	md := testMarkdown()
	html, err := md.Render(ctx, View("mail.override"), nil, "")
	if err != nil || !strings.Contains(html, `class="button button-primary"`) {
		t.Fatalf("framework button: %v", err)
	}
	md.LoadComponentsFrom("components.custom")
	html, err = md.Render(ctx, View("mail.override"), nil, "custom")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, `<a class="custom-button" href="https://example.com" style="color: #ff0000;">Go</a>`) {
		t.Errorf("override + view theme:\n%s", html)
	}
	if md.Theme() != "default" {
		t.Error("Theme")
	}
	md.AddTheme("mine", "p { color: blue; }")
	md.SetTheme("mine")
	html, err = md.Render(ctx, View("mail.plain", map[string]any{"name": "x"}), nil, "")
	if err != nil || !strings.Contains(html, `<p style="color: blue;">`) {
		t.Errorf("registered theme: %q %v", html, err)
	}
	if _, err := md.Render(ctx, View("mail.plain"), nil, "nope"); !errors.Is(err, ErrUnknownTheme) {
		t.Errorf("unknown theme: %v", err)
	}
	if _, err := md.Render(ctx, View("mail.missing"), nil, ""); err == nil {
		t.Error("missing view")
	}
	if _, err := md.RenderText(ctx, View("mail.missing"), nil); err == nil {
		t.Error("missing text view")
	}
}

// testMailMayHaveSpecificTextView.
func TestMarkdownWithTextView(t *testing.T) {
	p := Prepare(New().Markdown(View("mail.basic")).Text(View("mail.plaintext", map[string]any{"name": "T"})))
	html, text, err := p.RenderBodies(context.Background(), testMarkdown())
	if err != nil || !strings.Contains(html, "Hello Taylor") || strings.TrimSpace(text) != "Hello T (text)" {
		t.Errorf("RenderBodies = %q %v", text, err)
	}
	html, text, err = Prepare(New().HTML("<b>h</b>").Text(View("mail.plaintext"))).RenderBodies(context.Background(), nil)
	if err != nil || html != "<b>h</b>" || !strings.Contains(text, "(text)") {
		t.Errorf("html string + text: %q %q %v", html, text, err)
	}
}
