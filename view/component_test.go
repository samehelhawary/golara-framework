package view

import (
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

type cardData struct {
	katana.Component
	Title string
}

func cardFromMap(m map[string]any) (cardData, error) {
	var d cardData
	if a, ok := m["attributes"].(katana.Attributes); ok {
		d.Attributes = a
	}
	if s, ok := m["slot"].(katana.Slot); ok {
		d.Slot = s
	}
	d.Title, _ = katana.As[string](d.Attributes.Get("title"))
	return d, nil
}

func card(w *katana.Writer, d cardData) error {
	w.Raw("<div>")
	katana.Escape(w, d.Title)
	w.Raw("|")
	katana.Escape(w, d.Slot)
	w.Raw("</div>")
	return nil
}

// Source: DynamicComponentTest (rendering a component found by name)
func TestComponent(t *testing.T) {
	reset(t)
	Register(
		Typed(Binding[cardData]{Name: "components.card", Func: card, FromMap: cardFromMap}),
		Typed(Binding[cardData]{Name: "components.forms.index", Func: card, FromMap: cardFromMap}),
		Typed(Binding[cardData]{Name: "components.menu.menu", Func: card, FromMap: cardFromMap}),
	)
	for name, want := range map[string]string{"card": "components.card", "forms": "components.forms.index", "menu": "components.menu.menu", "menu/menu": "components.menu.menu"} {
		if got, ok := ComponentView(name); !ok || got != want {
			t.Errorf("ComponentView(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	if _, ok := ComponentView("nope"); ok {
		t.Error("ComponentView(nope) found a view")
	}

	w := katana.NewWriter(context.Background())
	if err := Component(w, "card", katana.AttributesOf("title", katana.HTML("A &amp; B")), katana.NewSlot("<b>s</b>", katana.Attributes{}), nil); err != nil {
		t.Fatal(err)
	}
	if got := w.String(); got != "<div>A &amp; B|<b>s</b></div>" {
		t.Errorf("got %q", got)
	}
	if err := Component(w, "nope", katana.Attributes{}, katana.Slot{}, nil); !errors.Is(err, ErrComponentNotFound) {
		t.Errorf("err = %v", err)
	}
}

// Namespaced components: <x-ns::name> resolves to ns::components.name,
// then ns::name, unless WithNamespace gives the namespace's prefixes
// (the source framework's View::replaceNamespace, used by Markdown mail).
func TestComponentNamespaces(t *testing.T) {
	reset(t)
	Register(
		Typed(Binding[cardData]{Name: "mail::components.html.button", Func: card, FromMap: cardFromMap}),
		Typed(Binding[cardData]{Name: "mail::components.text.button", Func: card, FromMap: cardFromMap}),
		Typed(Binding[cardData]{Name: "components.mail.html.button", Func: card, FromMap: cardFromMap}),
		Typed(Binding[cardData]{Name: "pkg::alert", Func: card, FromMap: cardFromMap}),
		Typed(Binding[cardData]{Name: "pkg::components.card", Func: card, FromMap: cardFromMap}),
	)
	ctx := context.Background()
	for name, want := range map[string]string{"pkg::alert": "pkg::alert", "pkg::card": "pkg::components.card"} {
		if got, ok := ResolveComponent(ctx, name); !ok || got != want {
			t.Errorf("ResolveComponent(%q) = %q, %v", name, got, ok)
		}
	}
	html := WithNamespace(ctx, "mail", "components.mail.html.", "mail::components.html.")
	text := WithNamespace(html, "mail", "components.mail.text.", "mail::components.text.")
	other := WithNamespace(text, "pkg", "nowhere.")
	for _, c := range []struct {
		ctx        context.Context
		name, want string
	}{
		{html, "mail::button", "components.mail.html.button"},
		{text, "mail::button", "mail::components.text.button"},
		{other, "mail::button", "mail::components.text.button"},
	} {
		if got, ok := ResolveComponent(c.ctx, c.name); !ok || got != c.want {
			t.Errorf("ResolveComponent(%q) = %q, %v; want %q", c.name, got, ok, c.want)
		}
	}
	if _, ok := ResolveComponent(other, "pkg::alert"); ok {
		t.Error("hinted namespaces only use their prefixes")
	}
	if _, ok := ResolveComponent(html, "mail::nope"); ok {
		t.Error("mail::nope")
	}
	if _, ok := namespaceHints(nil, "mail"); ok { //nolint:staticcheck // a nil context is allowed
		t.Error("nil ctx")
	}
	w := katana.NewWriter(text)
	if err := Component(w, "mail::button", katana.AttributesOf("title", "T"), katana.NewSlot("s", katana.Attributes{}), nil); err != nil || w.String() != "<div>T|s</div>" {
		t.Errorf("Component = %q %v", w.String(), err)
	}
}
