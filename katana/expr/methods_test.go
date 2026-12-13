package expr

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

func TestMethods(t *testing.T) {
	bag := katana.AttributesOf("class", "c", "id", "x", "data-n", 3, "on", true, "f", "1.5", "wire:model", "m")
	vars := map[string]any{
		"attributes": bag, "slot": katana.NewSlot("<b>hi</b>", katana.AttributesOf("class", "s")),
		"blank": katana.NewSlot("<!-- c -->", katana.Attributes{}), "none": katana.Slot{}, "m": map[string]any{"b": 2, "a": 1},
		"keys": []any{"id", "on"},
	}
	html := func(v any) string {
		w := katana.NewWriter(context.Background())
		katana.Escape(w, v)
		return w.String()
	}
	tests := []struct{ src, want string }{
		{`attributes.Merge("class", "btn", "type", "button")`, `class="btn c" type="button" id="x" data-n="3" on="on" f="1.5" wire:model="m"`},
		{`attributes.merge({type: "button", class: "btn"}).only("type", "class")`, `type="button" class="btn c"`},
		{`attributes.merge(['class' => 'btn']).only(['class'])`, `class="btn c"`},
		{`attributes.merge(m).only("a", "b")`, `a="1" b="2"`},
		{`attributes.only(keys)`, `id="x" on="on"`},
		{`attributes.Class("p-4", ["a", "b"], {"hidden": false, "flex": true}).only("class")`, `class="p-4 a b flex c"`},
		{`attributes.class(m).only("class")`, `class="a b c"`},
		{`attributes.Style("color: red").only("style")`, `style="color: red;"`},
		{`attributes.Except("id", "on", "f", "data-n", "wire:model")`, `class="c"`},
		{`attributes.without("class", "on", "f", "data-n", "wire:model")`, `id="x"`},
		{`attributes.whereStartsWith("wire:")`, `wire:model="m"`},
		{`attributes.thatStartWith("da")`, `data-n="3"`},
		{`attributes.whereDoesntStartWith("c", "i", "d", "o", "f")`, `wire:model="m"`},
		{`attributes.onlyProps("dataN")`, `data-n="3"`},
		{`attributes.exceptProps("dataN", "class", "id", "on", "f", "wire:model")`, ``},
		{`attributes.with("id", "y").only("id")`, `id="y"`},
		{`attributes.merge({"wire:model": attributes.prepends("live")}).only("wire:model")`, `wire:model="live m"`},
		{`attributes.get("id")`, `x`},
		{`attributes.get("nope", "def")`, `def`},
		{`attributes.first()`, `c`},
		{`attributes.has("id", "on")`, `true`},
		{`attributes.hasAny("nope", "on")`, `true`},
		{`attributes.exists("nope")`, `false`},
		{`attributes.missing("nope")`, `true`},
		{`attributes.filled("id")`, `true`},
		{`attributes.blank("nope")`, `true`},
		{`attributes.filledAny("nope", "id")`, `true`},
		{`attributes.string("data-n")`, `3`},
		{`attributes.string("nope", "d")`, `d`},
		{`attributes.boolean("on")`, `true`},
		{`attributes.boolean("nope", true)`, `true`},
		{`attributes.integer("data-n") + 1`, `4`},
		{`attributes.integer("nope", 9)`, `9`},
		{`attributes.float("f")`, `1.5`},
		{`attributes.float("nope", 2.5)`, `2.5`},
		{`attributes.Len()`, `6`},
		{`count(attributes.keys())`, `6`},
		{`attributes.map()["id"]`, `x`},
		{`attributes.isEmpty()`, `false`},
		{`attributes.only("nope").IsNotEmpty()`, `false`},
		{`attributes.toHtml()`, `class="c" id="x" data-n="3" on="on" f="1.5" wire:model="m"`},
		{`attributes["id"] + attributes.id`, `xx`},
		{`slot.isEmpty()`, `false`},
		{`slot.IsNotEmpty()`, `true`},
		{`blank.hasActualContent()`, `false`},
		{`slot.ToHTML()`, `<b>hi</b>`},
		{`slot.string()`, `&lt;b&gt;hi&lt;/b&gt;`},
		{`slot.attributes`, `class="s"`},
		{`slot.Attributes.merge({class: "x"})`, `class="x s"`},
		{`none ? "y" : "n"`, `n`},
		{`slot ? "y" : "n"`, `y`},
		{`empty(none)`, `true`},
	}
	for _, tt := range tests {
		x, err := Parse(tt.src)
		if err != nil {
			t.Errorf("%s: %v", tt.src, err)
			continue
		}
		v, err := x.Eval(context.Background(), Map{Vars: vars})
		if err != nil {
			t.Errorf("%s: %v", tt.src, err)
			continue
		}
		if got := html(v); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.src, got, tt.want)
		}
	}
	// Iterating a bag goes in its order; fields read attributes.
	var keys []string
	_ = Iterate(bag, func(k, _ any) error { keys = append(keys, k.(string)); return nil })
	if !slices.Equal(keys, []string{"class", "id", "data-n", "on", "f", "wire:model"}) {
		t.Errorf("keys %v", keys)
	}
	if v, ok, err := Field(bag, "id"); v != "x" || !ok || err != nil {
		t.Errorf("field: %v %v %v", v, ok, err)
	}
	if v, _, err := Index(bag, "id"); v != "x" || err != nil {
		t.Errorf("index: %v %v", v, err)
	}
	if !errors.Is(Iterate(bag, func(_, _ any) error { return ErrIndex }), ErrIndex) {
		t.Error("iterate error lost")
	}
	at, sl := Methods()
	if !slices.Contains(at, "Merge") || !slices.Contains(sl, "IsEmpty") || !IsMethod("merge") || IsMethod("Excerpt") {
		t.Errorf("method names %v %v", at, sl)
	}
}

func TestMethodErrors(t *testing.T) {
	vars := map[string]any{"attributes": katana.Attributes{}, "slot": katana.Slot{}, "s": "x", "nothing": nil}
	tests := []struct{ src, msg string }{
		{`attributes.isEmpty(1)`, "IsEmpty takes no arguments"},
		{`attributes.with("a")`, "With takes 2 argument(s), not 1"},
		{`attributes.get()`, "Get takes 1 to 2 arguments, not 0"},
		{`attributes.integer("a", "x")`, "the default of Integer must be an integer"},
		{`attributes.float("a", "x")`, "the default of Float must be a number"},
		{`attributes.prepends()`, "Prepends takes 1 argument(s)"},
		{`attributes.hasActualContent()`, "an attribute bag has no method hasActualContent"},
		{`slot.merge()`, "a slot has no method merge"},
		{`slot.isEmpty(1)`, "IsEmpty takes no arguments"},
		{`slot.nope`, "a slot has no field nope"},
		{`s.isEmpty()`, "cannot call isEmpty on string: only a component's attributes and slots have methods"},
		{`nothing.isEmpty()`, "cannot call isEmpty on nil"},
		{`undefined.isEmpty()`, "undefined variable undefined"},
		{`attributes.get(nope)`, "undefined variable nope"},
		{`attributes.merge({a: nope})`, "undefined variable nope"},
		{`attributes.merge({nope: 1})`, ""},
		{`attributes.merge([nope => 1])`, "undefined variable nope"},
	}
	for _, tt := range tests {
		x, err := Parse(tt.src)
		if err != nil {
			t.Errorf("%s: %v", tt.src, err)
			continue
		}
		_, err = x.Eval(context.Background(), Map{Vars: vars})
		if tt.msg == "" {
			if err != nil {
				t.Errorf("%s: %v", tt.src, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tt.msg) {
			t.Errorf("%s: error %v, want %q", tt.src, err, tt.msg)
		}
	}
	if _, err := Parse(`attributes.merge(`); err == nil {
		t.Error("unclosed method call parsed")
	}
}
