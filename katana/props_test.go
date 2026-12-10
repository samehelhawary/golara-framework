package katana

import (
	"context"
	"testing"
)

func TestTakeProp(t *testing.T) {
	bag := AttributesOf("user-id", HTML("7"), "class", "x", "title", nil)
	var id int
	if v, ok := TakeProp(&bag, &id, false, "userId", "user-id"); !ok || v != nil {
		t.Fatalf("TakeProp = %v, %v", v, ok)
	}
	eq(t, id, 7)
	eq(t, bag.Has("user-id"), false)
	eq(t, bag.Has("class"), true)

	// Given: dropped from the bag, the field kept.
	bag = AttributesOf("kind", "warn")
	kind := "info"
	if _, ok := TakeProp(&bag, &kind, true, "kind"); !ok {
		t.Fatal("given prop failed")
	}
	eq(t, kind, "info")
	eq(t, bag.Len(), 0)

	// Missing, and nil: the field kept.
	bag = AttributesOf("title", nil)
	title := "default"
	if _, ok := TakeProp(&bag, &title, false, "kind"); !ok {
		t.Fatal("missing prop failed")
	}
	if _, ok := TakeProp(&bag, &title, false, "title"); !ok {
		t.Fatal("nil prop failed")
	}
	eq(t, title, "default")
	eq(t, bag.Len(), 0)

	// A value that does not convert is returned.
	bag = AttributesOf("count", "many")
	var count int
	if v, ok := TakeProp(&bag, &count, false, "count"); ok || v != "many" {
		t.Errorf("TakeProp = %v, %v; want many, false", v, ok)
	}
}

func TestSlotOf(t *testing.T) {
	eq(t, string(SlotOf("<b>").ToHTML()), "&lt;b&gt;")
	eq(t, string(SlotOf(HTML(" <b> ")).ToHTML()), "<b>")
	s := NewSlot("x", AttributesOf("class", "c"))
	eq(t, SlotOf(s).Attributes.Get("class"), any("c"))
	eq(t, string(SlotOf(42).ToHTML()), "42")
	eq(t, string(SlotOf([]int{1, 2}).ToHTML()), "[1 2]")
}

func TestPushComponentProps(t *testing.T) {
	w := NewWriter(context.Background())
	w.PushComponent(AttributesOf("color", "red"), Attr{Key: "size", Value: 2})
	w.PushComponent(Attributes{}, Attr{Key: "color", Value: HTML("blue")}, Attr{Key: "user-id", Value: 9})
	eq(t, Aware(w, "color", ""), "blue")
	eq(t, Aware(w, "userId", 0), 9)
	eq(t, Aware(w, "size", 0), 2)
	eq(t, Aware(w, "size", ""), "") // does not convert: the default
	w.PopComponent()
	eq(t, Aware(w, "color", ""), "red")
	eq(t, len(w.compProps), 1)
	w.PopComponent()
	w.PopComponent() // nothing to pop
	eq(t, len(w.compProps), 0)
	w.PushComponent(Attributes{}, Attr{Key: "a", Value: 1})
	w.Reset(context.Background())
	eq(t, len(w.comps)+len(w.compProps), 0)

	if n := testing.AllocsPerRun(100, func() {
		w.PushComponent(Attributes{}, Attr{Key: "color", Value: "x"}, Attr{Key: "size", Value: 1})
		w.PopComponent()
	}); n != 0 {
		t.Errorf("PushComponent allocates %v times", n)
	}
}

func TestAttributesRenderNumbers(t *testing.T) {
	bag := AttributesOf("a", 1, "b", int64(-2), "c", 1.5)
	eq(t, string(bag.ToHTML()), `a="1" b="-2" c="1.5"`)
	eq(t, NewAttributes().Len(), 0)
}
