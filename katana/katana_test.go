package katana

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"
)

type stringer struct{}

func (stringer) String() string { return "<s>" }

type lener int

func (l lener) Len() int { return int(l) }

type ctxKey struct{}

type ptrStringer struct{ s string }

func (p *ptrStringer) String() string { return p.s }

type badValuer struct{}

func (badValuer) Value() (driver.Value, error) { return nil, errors.New("bad value") }

type loopValuer struct{}

func (loopValuer) Value() (driver.Value, error) { return loopValuer{}, nil }

func ptr[T any](v T) *T { return &v }

// Echo values where Go's defaults would be wrong in a page: nil
// pointers, pointers to simple values, nullable SQL values and times.
func TestEscapeNullableAndPointers(t *testing.T) {
	at := time.Date(2026, 12, 10, 9, 30, 5, 0, time.FixedZone("X", 3600))
	var nilStringer *ptrStringer
	var nilErr error
	var nilMap map[string]int
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"time", at, "2026-12-10 09:30:05"},
		{"*time", &at, "2026-12-10 09:30:05"},
		{"nil *time", (*time.Time)(nil), ""},
		{"*string", ptr("<a>"), "&lt;a&gt;"},
		{"nil *string", (*string)(nil), ""},
		{"*int", ptr(1), "1"}, {"*int32", ptr(int32(2)), "2"}, {"*int64", ptr(int64(3)), "3"}, {"*uint64", ptr(uint64(4)), "4"},
		{"*float64", ptr(1.5), "1.5"}, {"*bool", ptr(false), "false"}, {"*HTML", ptr(HTML("<b>")), "<b>"},
		{"nil *int", (*int)(nil), ""}, {"nil *int32", (*int32)(nil), ""}, {"nil *int64", (*int64)(nil), ""}, {"nil *uint64", (*uint64)(nil), ""},
		{"nil *float64", (*float64)(nil), ""}, {"nil *bool", (*bool)(nil), ""}, {"nil *HTML", (*HTML)(nil), ""},
		{"nil stringer ptr", nilStringer, ""},
		{"stringer ptr", &ptrStringer{"<p>"}, "&lt;p&gt;"},
		{"nil error", nilErr, ""},
		{"nil map", nilMap, ""},
		{"null string valid", sql.NullString{String: "<n>", Valid: true}, "&lt;n&gt;"},
		{"null string null", sql.NullString{}, ""},
		{"null generic", sql.Null[int64]{V: 7, Valid: true}, "7"},
		{"null generic null", sql.Null[int64]{}, ""},
		{"null time", sql.NullTime{Time: at, Valid: true}, "2026-12-10 09:30:05"},
		{"valuer loop", loopValuer{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := render(func(w *Writer) { Escape(w, tt.in) }); got != tt.want {
				t.Errorf("Escape(%#v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	if got := render(func(w *Writer) { Unescaped(w, ptr("<u>")) }); got != "<u>" {
		t.Errorf("unescaped *string = %q", got)
	}
	w := NewWriter(context.Background())
	Escape(w, badValuer{})
	if w.Err() == nil || w.Len() != 0 {
		t.Errorf("valuer error = %v, %q", w.Err(), w.String())
	}
}

func render(f func(w *Writer)) string {
	w := NewWriter(context.Background())
	f(w)
	return w.String()
}

// Source: SupportHelpersTest::testE, BladeEchoTest (escaping semantics)
func TestEscape(t *testing.T) {
	var nilPtr *int
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"string", `<a href="x">'&'</a>`, "&lt;a href=&quot;x&quot;&gt;&#039;&amp;&#039;&lt;/a&gt;"},
		{"double encode", "&amp;", "&amp;amp;"},
		{"unicode", "héllo ✓", "héllo ✓"},
		{"invalid utf8", "a\xffb", "a\uFFFDb"},
		{"html", HTML("<b>"), "<b>"},
		{"htmlable", htmlable{}, "<i>"},
		{"renderer", RendererFunc(func(w *Writer) error { w.Raw("<r>"); return nil }), "<r>"},
		{"bytes", []byte("<"), "&lt;"},
		{"nil", nil, ""},
		{"nil ptr", nilPtr, ""},
		{"int", -42, "-42"},
		{"int8", int8(1), "1"}, {"int16", int16(2), "2"}, {"int32", int32(3), "3"}, {"int64", int64(4), "4"},
		{"uint", uint(5), "5"}, {"uint8", uint8(6), "6"}, {"uint16", uint16(7), "7"}, {"uint32", uint32(8), "8"}, {"uint64", uint64(9), "9"},
		{"float", 1.5, "1.5"},
		{"float int", 1e6, "1000000"},
		{"float huge", 1e21, "1e+21"},
		{"float tiny", 1e-7, "1e-07"},
		{"float32", float32(0.25), "0.25"},
		{"bool", true, "true"},
		{"error", errors.New("<e>"), "&lt;e&gt;"},
		{"stringer", stringer{}, "&lt;s&gt;"},
		{"default", struct{ A string }{"<"}, "{&lt;}"},
		{"duration", time.Second, "1s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := render(func(w *Writer) { Escape(w, tt.in) }); got != tt.want {
				t.Errorf("Escape(%#v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	if got := render(func(w *Writer) { Escape(w, "<x>") }); got != "&lt;x&gt;" {
		t.Errorf("typed string = %q", got)
	}
	if got := render(func(w *Writer) { EscapeAttr(w, `"`) }); got != "&quot;" {
		t.Errorf("attr = %q", got)
	}
}

type htmlable struct{}

func (htmlable) ToHTML() HTML { return "<i>" }

// Source: BladeEchoTest::testEchosAreCompiled ({!! !!} is raw)
func TestUnescaped(t *testing.T) {
	cases := map[string]any{"<b>": "<b>", "<c>": []byte("<c>"), "<d>": stringer{}, "7": 7, "<h>": HTML("<h>")}
	for want, in := range cases {
		if want == "<d>" {
			want = "<s>"
		}
		if got := render(func(w *Writer) { Unescaped(w, in) }); got != want {
			t.Errorf("Unescaped(%#v) = %q, want %q", in, got, want)
		}
	}
	if got := render(func(w *Writer) { Unescaped(w, "<x>") }); got != "<x>" {
		t.Errorf("typed = %q", got)
	}
}

func TestEscapeString(t *testing.T) {
	if s := "plain text"; EscapeString(s) != s {
		t.Errorf("plain changed")
	}
	if got := EscapeString(`a<b`); got != "a&lt;b" {
		t.Errorf("got %q", got)
	}
	if got := EscapeString("é"); got != "é" {
		t.Errorf("got %q", got)
	}
}

func TestWriter(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey{}, 1)
	w := Acquire(ctx)
	if w.Context() != ctx || w.Len() != 0 || w.Err() != nil {
		t.Fatal("fresh writer state")
	}
	w.Raw("a")
	w.RawBytes([]byte("b"))
	if n, err := w.Write([]byte("c")); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := w.WriteString("d"); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if string(w.Bytes()) != "abcd" {
		t.Fatalf("bytes = %q", w.Bytes())
	}
	var out bytes.Buffer
	if n, err := w.WriteTo(&out); n != 4 || err != nil || out.String() != "abcd" {
		t.Fatalf("WriteTo = %d %v %q", n, err, out.String())
	}
	e1, e2 := errors.New("1"), errors.New("2")
	w.Fail(nil)
	w.Fail(e1)
	w.Fail(e2)
	if !errors.Is(w.Err(), e1) || errors.Is(w.Err(), e2) {
		t.Errorf("Err = %v", w.Err())
	}
	w.Truncate(2)
	w.Truncate(10)
	w.Truncate(-1)
	if w.Len() != 0 {
		t.Errorf("truncate: %q", w.String())
	}
	Release(w)
	Release(nil)
	big := NewWriter(context.Background())
	big.Raw(strings.Repeat("x", maxRetained+1))
	Release(big)
	if w2 := Acquire(context.Background()); w2.Context() == nil || w2.Len() != 0 || w2.Err() != nil {
		t.Errorf("reacquired writer not reset")
	}
}

func TestCapture(t *testing.T) {
	w := NewWriter(context.Background())
	w.Raw("before|")
	h, err := w.Capture(func(w *Writer) error { w.Raw("<inner>"); return nil })
	if err != nil || h != "<inner>" || w.String() != "before|" {
		t.Fatalf("capture = %q %v, writer %q", h, err, w.String())
	}
	boom := errors.New("boom")
	h, err = w.Capture(func(w *Writer) error { w.Raw("x"); return boom })
	if !errors.Is(err, boom) || h != "x" || !errors.Is(w.Err(), boom) {
		t.Fatalf("capture error = %q %v %v", h, err, w.Err())
	}
	if HTML("a").String() != "a" || HTML("b").ToHTML() != "b" {
		t.Error("HTML methods")
	}
	w2 := NewWriter(context.Background())
	Escape(w2, RendererFunc(func(*Writer) error { return boom }))
	if !errors.Is(w2.Err(), boom) {
		t.Errorf("renderer error not recorded")
	}
}

// Source: ManagesLoops (addLoop / incrementLoopIndices), BladeForeachStatementsTest loop variable cases
func TestLoop(t *testing.T) {
	w := NewWriter(context.Background())
	outer := w.PushLoop(3)
	var got []Loop
	for range 3 {
		outer.Next()
		got = append(got, *outer)
	}
	want := []Loop{
		{Index: 0, Iteration: 1, Remaining: 2, Count: 3, First: true, Odd: true, Depth: 1},
		{Index: 1, Iteration: 2, Remaining: 1, Count: 3, Even: true, Depth: 1},
		{Index: 2, Iteration: 3, Remaining: 0, Count: 3, Last: true, Odd: true, Depth: 1},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("iteration %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// Nesting past the inline slots, parents and unknown counts.
	loops := []*Loop{outer}
	for range 6 {
		loops = append(loops, w.PushLoop(-1))
	}
	deep := loops[len(loops)-1]
	if deep.Depth != 7 || deep.Parent != loops[5] || loops[1].Parent != outer || deep.Count != -1 || deep.Remaining != -1 {
		t.Fatalf("deep loop = %+v", deep)
	}
	deep.Next()
	if deep.Last || deep.Remaining != -1 || !deep.First {
		t.Errorf("unknown count loop = %+v", deep)
	}
	for range 7 {
		w.PopLoop()
	}
	w.PopLoop() // extra pops are ignored
	if l := w.PushLoop(0); l.Depth != 1 || l.Parent != nil {
		t.Errorf("after popping all: %+v", l)
	}
}

// Source: BladeIfEmptyStatementsTest, BladeIfIssetStatementsTest (runtime semantics)
func TestEmptyIsset(t *testing.T) {
	type point struct{ X int }
	var nilPtr *point
	var nilMap map[int]int
	empties := []any{nil, "", false, 0, int64(0), 0.0, HTML(""), []any{}, []string{}, []int(nil), map[string]any{}, map[string]string{}, lener(0), []point{}, nilMap, nilPtr, point{}, uint(0), [0]int{}}
	for _, v := range empties {
		if !Empty(v) {
			t.Errorf("Empty(%#v) = false", v)
		}
	}
	full := []any{"0", "x", true, 1, int64(1), 0.1, HTML("x"), []any{1}, []string{""}, []int{0}, map[string]any{"a": 1}, map[string]string{"a": ""}, lener(1), []point{{}}, &point{}, point{1}, map[int]int{1: 1}}
	for _, v := range full {
		if Empty(v) {
			t.Errorf("Empty(%#v) = true", v)
		}
	}
	if !Empty([]point(nil)) || Empty([]point{{}}) || !Empty[*point](nil) {
		t.Error("typed Empty")
	}
	if Isset[any](nil) || Isset(nilPtr) || Isset(nilMap) || Isset[[]int](nil) || Isset[error](nil) {
		t.Error("Isset of nil values")
	}
	for _, v := range []any{"", 0, false, int8(0), 0.0, HTML(""), point{}, &point{}, []int{}, map[int]int{}} {
		if !Isset(v) {
			t.Errorf("Isset(%#v) = false", v)
		}
	}
}

func BenchmarkEscape(b *testing.B) {
	w := NewWriter(context.Background())
	s := `Tom & Jerry's "<great>" adventure`
	b.ReportAllocs()
	for b.Loop() {
		w.Truncate(0)
		Escape(w, s)
	}
}

func BenchmarkEscapePlain(b *testing.B) {
	w := NewWriter(context.Background())
	s := "a plain title without any special characters at all"
	b.ReportAllocs()
	for b.Loop() {
		w.Truncate(0)
		Escape(w, s)
	}
}

func BenchmarkEscapeInt(b *testing.B) {
	w := NewWriter(context.Background())
	b.ReportAllocs()
	for b.Loop() {
		w.Truncate(0)
		Escape(w, 123456)
	}
}
