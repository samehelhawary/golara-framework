package katana

import (
	"context"
	"strings"
	"testing"
)

func TestComponentSlotIsEmpty(t *testing.T) {
	// Source: ComponentTest::testComponentSlotIsEmpty
	eq(t, Slot{}.IsEmpty(), true)
	eq(t, Slot{}.IsNotEmpty(), false)
	eq(t, NewSlot("  ", Attributes{}).IsEmpty(), true)
}

func TestComponentSlotSanitizedEmpty(t *testing.T) {
	// Source: ComponentTest::testComponentSlotSanitizedEmpty
	slot := NewSlot("<!-- test -->", Attributes{})
	lineBreaking := Slot{html: "\n  \t"}
	complexSlot := NewSlot(`<!--
        <p>commented HTML</p>
        <img border="0" src="" alt="">
        -->`, Attributes{})
	eq(t, slot.HasActualContent(), false)
	eq(t, lineBreaking.HasActualContent(), false)
	eq(t, complexSlot.HasActualContent(), false)
	eq(t, NewSlot("<!-- unclosed", Attributes{}).HasActualContent(), false)
}

func TestComponentSlotSanitizedNotEmpty(t *testing.T) {
	// Source: ComponentTest::testComponentSlotSanitizedNotEmpty
	slot := NewSlot("<!-- test -->not empty", Attributes{})
	lineBreaking := NewSlot("\ntest  \t", Attributes{})
	complexSlot := NewSlot(`before<!--
        <p>commented HTML</p>
        <img border="0" src="" alt="">
        -->after`, Attributes{})
	eq(t, slot.HasActualContent(), true)
	eq(t, lineBreaking.HasActualContent(), true)
	eq(t, complexSlot.HasActualContent(), true)
	// A filter replaces the default sanitizer.
	eq(t, slot.HasActualContent(func(string) string { return "" }), false)
	eq(t, Slot{}.HasActualContent(func(string) string { return "x" }), true)
}

func TestComponentSlotIsNotEmpty(t *testing.T) {
	// Source: ComponentTest::testComponentSlotIsNotEmpty
	eq(t, NewSlot("test", Attributes{}).HasActualContent(), true)
	eq(t, NewSlot("test<!-- test -->", Attributes{}).HasActualContent(), true)
	eq(t, NewSlot(`t<!--
        <p>Look at this cool image:</p>
        <img border="0" src="pic_trulli.jpg" alt="Trulli">
        -->est`, Attributes{}).HasActualContent(), true)
}

func TestSlotValues(t *testing.T) {
	s := NewSlot("  <b>hi</b>\n", AttributesOf("class", HTML("x")))
	eq(t, s.ToHTML(), HTML("<b>hi</b>"))
	eq(t, s.String(), "<b>hi</b>")
	eq(t, s.IsNotEmpty(), true)
	eq(t, bagHTML(s.Attributes), `class="x"`)
	eq(t, TextSlot("<i> ").ToHTML(), HTML("&lt;i&gt; "))

	w := NewWriter(context.Background())
	Escape(w, s)
	Unescaped(w, AttributesOf("id", "a&b"))
	eq(t, w.String(), `<b>hi</b>id="a&amp;b"`)
}

func TestTakeHTMLAndSlot(t *testing.T) {
	w := NewWriter(context.Background())
	w.Raw("before")
	m := w.Mark()
	w.Raw("  <p>slot</p> ")
	s := w.TakeSlot(m, AttributesOf("a", "1"))
	eq(t, s.ToHTML(), HTML("<p>slot</p>"))
	eq(t, bagHTML(s.Attributes), `a="1"`)
	eq(t, w.String(), "before")

	eq(t, w.TakeSlot(w.Mark(), Attributes{}).IsEmpty(), true)
	eq(t, w.TakeSlot(99, Attributes{}).IsEmpty(), true)

	m = w.Mark()
	w.Raw(" x ")
	eq(t, w.TakeHTML(m), HTML(" x "))
	eq(t, w.String(), "before")
	eq(t, w.TakeHTML(w.Mark()), HTML(""))
	eq(t, w.TakeHTML(-5), HTML("before"))
	eq(t, w.String(), "")
}

func TestAwareAndComponentFrames(t *testing.T) {
	w := NewWriter(context.Background())
	eq(t, Aware(w, "color", "gray"), "gray")
	w.PushComponent(AttributesOf("color", HTML("purple"), "user-id", 7, "size", "big"))
	w.PushComponent(AttributesOf("title", HTML("x")))
	eq(t, Aware(w, "color", "gray"), "purple")
	eq(t, Aware(w, "userId", 0), 7)
	eq(t, Aware(w, "user-id", 0), 7)
	eq(t, Aware(w, "size", 0), 0) // does not convert: the default
	eq(t, Aware(w, "title", ""), "x")
	w.PushComponent(AttributesOf("color", HTML("red")))
	eq(t, Aware(w, "color", "gray"), "red") // innermost first
	w.PopComponent()
	w.PopComponent()
	eq(t, Aware(w, "title", "none"), "none")
	eq(t, Aware(w, "color", "gray"), "purple")
	w.PopComponent()
	w.PopComponent() // popping an empty stack is harmless
	eq(t, Aware(w, "color", "gray"), "gray")

	w.PushComponent(AttributesOf("color", "blue"))
	w.Reset(context.Background())
	eq(t, Aware(w, "color", "gray"), "gray")
	eq(t, len(w.comps), 0)
}

func TestAs(t *testing.T) {
	check := func(name string, got, want any, ok, wantOK bool) {
		t.Helper()
		if ok != wantOK || (ok && got != want) {
			t.Errorf("%s: got %v, %v; want %v, %v", name, got, ok, want, wantOK)
		}
	}
	s, ok := As[string]("x")
	check("string", s, "x", ok, true)
	s, ok = As[string](HTML("a &amp; b"))
	check("html→string", s, "a & b", ok, true)
	s, ok = As[string](NewSlot("&lt;i&gt;", Attributes{}))
	check("slot→string", s, "<i>", ok, true)
	_, ok = As[string](3)
	check("int→string", nil, nil, ok, false)

	h, ok := As[HTML]("<b>")
	check("string→html", h, HTML("&lt;b&gt;"), ok, true)
	h, ok = As[HTML](NewSlot("<b>", Attributes{}))
	check("slot→html", h, HTML("<b>"), ok, true)
	_, ok = As[HTML](1)
	check("int→html", nil, nil, ok, false)

	sl, ok := As[Slot]("<b>")
	check("string→slot", sl.ToHTML(), HTML("&lt;b&gt;"), ok, true)
	sl, ok = As[Slot](HTML(" <b> "))
	check("html→slot", sl.ToHTML(), HTML("<b>"), ok, true)
	_, ok = As[Slot](1)
	check("int→slot", nil, nil, ok, false)

	for _, c := range []struct {
		v    any
		want bool
		ok   bool
	}{{true, true, true}, {"true", true, true}, {HTML("1"), true, true}, {"false", false, true}, {"0", false, true}, {"", false, true}, {"maybe", false, false}, {1, false, false}} {
		b, ok := As[bool](c.v)
		check("bool", b, c.want, ok, c.ok)
	}

	i, ok := As[int]("42")
	check("int", i, 42, ok, true)
	i, ok = As[int](HTML(" 7 "))
	check("int html", i, 7, ok, true)
	i, ok = As[int](3.0)
	check("int float", i, 3, ok, true)
	_, ok = As[int](3.5)
	check("int frac", nil, nil, ok, false)
	_, ok = As[int](float32(1e30))
	check("int big float", nil, nil, ok, false)
	i, ok = As[int]("2.0")
	check("int float text", i, 2, ok, true)
	_, ok = As[int]("x")
	check("int text", nil, nil, ok, false)
	i8, ok := As[int8](int16(100))
	check("int8", i8, int8(100), ok, true)
	_, ok = As[int8](300)
	check("int8 overflow", nil, nil, ok, false)
	i16, ok := As[int16](int8(-3))
	check("int16", i16, int16(-3), ok, true)
	i32, ok := As[int32](uint8(9))
	check("int32", i32, int32(9), ok, true)
	i64, ok := As[int64](uint64(1) << 62)
	check("int64", i64, int64(1)<<62, ok, true)
	_, ok = As[int64](uint64(1) << 63)
	check("int64 overflow", nil, nil, ok, false)
	_, ok = As[int](true)
	check("int bool", nil, nil, ok, false)

	u, ok := As[uint](int32(5))
	check("uint", u, uint(5), ok, true)
	_, ok = As[uint](-1)
	check("uint negative", nil, nil, ok, false)
	u8, ok := As[uint8](uint16(200))
	check("uint8", u8, uint8(200), ok, true)
	_, ok = As[uint8](uint(256))
	check("uint8 overflow", nil, nil, ok, false)
	u16, ok := As[uint16](uint32(7))
	check("uint16", u16, uint16(7), ok, true)
	u32, ok := As[uint32]("12")
	check("uint32", u32, uint32(12), ok, true)
	u64, ok := As[uint64]("18446744073709551615")
	check("uint64", u64, uint64(18446744073709551615), ok, true)
	u64, ok = As[uint64](int64(8))
	check("uint64 int", u64, uint64(8), ok, true)
	u64, ok = As[uint64](uint8(1))
	check("uint64 small", u64, uint64(1), ok, true)

	f, ok := As[float64]("1.5")
	check("float64", f, 1.5, ok, true)
	f, ok = As[float64](2)
	check("float64 int", f, 2.0, ok, true)
	_, ok = As[float64]("x")
	check("float64 text", nil, nil, ok, false)
	f32, ok := As[float32](HTML("0.5"))
	check("float32", f32, float32(0.5), ok, true)

	type custom struct{ A int }
	c, ok := As[custom](custom{A: 1})
	check("custom", c, custom{A: 1}, ok, true)
	_, ok = As[custom]("x")
	check("custom miss", nil, nil, ok, false)
}

func TestEchoSlotAndAttributesDoNotAllocate(t *testing.T) {
	w := NewWriter(context.Background())
	slot := NewSlot("<b>content</b>", Attributes{})
	bag := AttributesOf("class", HTML("btn"), "id", "x")
	allocs := testing.AllocsPerRun(100, func() {
		w.Reset(context.Background())
		Escape(w, slot)
		Escape(w, bag)
	})
	if allocs != 0 {
		t.Errorf("allocs = %v, want 0", allocs)
	}
	if !strings.Contains(w.String(), `class="btn" id="x"`) {
		t.Errorf("output %q", w.String())
	}
}

func TestResetWithoutContext(t *testing.T) {
	var ctx context.Context // nil: Reset falls back to context.Background
	w := NewWriter(ctx)
	if w.Context() == nil {
		t.Fatal("nil context")
	}
}
