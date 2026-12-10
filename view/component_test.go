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
