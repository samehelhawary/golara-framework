package example

import (
	"bytes"
	"context"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
	"github.com/samehelhawary/golara-framework/katana"
)

// The checked-in generated code is what golara gen views produces now.
func TestGeneratedIsCurrent(t *testing.T) {
	files, err := compiler.Generate(compiler.Options{Dir: ".", LineDirectives: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 17 {
		t.Fatalf("%d views", len(files))
	}
	for _, f := range files {
		have, err := os.ReadFile(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), f.Source) {
			t.Errorf("%s is stale: run go generate", f.Name)
		}
	}
	if stale, err := compiler.Stale(".", files); err != nil {
		t.Errorf("stale = %v, %v", stale, err)
	}
}

func render(t *testing.T, fn func(*katana.Writer) error) string {
	t.Helper()
	w := katana.NewWriter(context.Background())
	if err := fn(w); err != nil {
		t.Fatal(err)
	}
	return w.String()
}

// Source: BladeIfStatementsTest, BladeElseIfStatementsTest, BladeUnlessStatementsTest,
// BladeIfIssetStatementsTest, BladeIfEmptyStatementsTest, BladeForelseStatementsTest,
// BladeBreakStatementsTest, BladeContinueStatementsTest, BladeVerbatimTest,
// BladeEchoTest, BladeEscapedTest, BladeBoolTest (rendered output, including the
// newline dropped after each directive), ManagesLoops ($loop)
func TestFlow(t *testing.T) {
	note := "hi <b>"
	d := NewControlFlowData()
	d.Users = []User{
		{Name: "Ann", Admin: true, Roles: []string{"a", "skip", "b"}},
		{Name: "Bob", Roles: []string{"x", "stop", "y"}},
		{Name: "Cy"},
	}
	d.N, d.Note, d.Mode = 3, &note, "grid"
	got := render(t, func(w *katana.Writer) error { return ControlFlow(w, d) })
	want := "\n<section>\n  <p>3 users</p>\n  <p>mode grid</p>\n  <p>note: hi &lt;b&gt;</p>\n" +
		"    <b>two or three</b>\n    <ol>\n" +
		"  <li>0:Ann (admin) [1/3*]\n              <i>1.1 A</i>\n                   <i>1.3 B</i>\n    </li>\n" +
		"  <li>1:Bob [2/3]\n              <i>2.1 X</i>\n           </ol>\n" +
		"<p>total 3, true, <em>raw</em></p>\n012k0k1{{ not echoed }} @if(x)\n{{ literal }} me@example.com @if\n</section>\n"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	d = NewControlFlowData()
	d.N = 1
	got = render(t, func(w *katana.Writer) error { return ControlFlow(w, d) })
	for _, part := range []string{"<p>no users</p>", "<p>empty!</p>", "<b>one</b>", "<li>nobody</li>", "total 0, false,"} {
		if !strings.Contains(got, part) {
			t.Errorf("empty render lacks %q:\n%s", part, got)
		}
	}
	if strings.Contains(got, "note:") || strings.Contains(got, "mode ") {
		t.Errorf("unset note or default mode rendered:\n%s", got)
	}
	d.N = 7
	if got = render(t, func(w *katana.Writer) error { return ControlFlow(w, d) }); !strings.Contains(got, "<b>many</b>") {
		t.Errorf("default case missing:\n%s", got)
	}
	d.Users = []User{{Name: "Solo"}}
	if got = render(t, func(w *katana.Writer) error { return ControlFlow(w, d) }); !strings.Contains(got, "<p>one user</p>") || !strings.Contains(got, "[1/1*]") {
		t.Errorf("one user:\n%s", got)
	}
}

func items(n int) []Item {
	out := make([]Item, n)
	for i := range out {
		out[i] = Item{ID: i + 1, Name: "Item <" + strconv.Itoa(i) + "> & co", Price: float64(i) + 0.5}
	}
	return out
}

func TestList(t *testing.T) {
	got := render(t, func(w *katana.Writer) error { return List(w, ListData{Title: "Shop & more", Items: items(2)}) })
	want := handList("Shop & more", items(2))
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	var tuned bytes.Buffer
	writeTunedList(&tuned, "Shop & more", items(2))
	if tuned.String() != want {
		t.Errorf("tuned = %q", tuned.String())
	}
}

// handList writes the list page by hand.
func handList(title string, items []Item) string {
	var b bytes.Buffer
	writeHandList(&b, title, items)
	return b.String()
}

// writeHandList is the hand-written bytes.Buffer version of the list
// page the exit criterion compares against: WriteString for static
// text, allocation-free escaping and number formatting into the
// buffer's spare capacity.
func writeHandList(b *bytes.Buffer, title string, items []Item) {
	b.WriteString("<!DOCTYPE html>\n<html>\n<head><title>")
	b.Write(katana.AppendEscaped(b.AvailableBuffer(), title))
	b.WriteString("</title></head>\n<body>\n<h1>")
	b.Write(katana.AppendEscaped(b.AvailableBuffer(), title))
	b.WriteString("</h1>\n<ul>\n")
	for i, it := range items {
		b.WriteString("  <li data-n=\"")
		b.Write(strconv.AppendInt(b.AvailableBuffer(), int64(i+1), 10))
		b.WriteString("\"")
		if i == len(items)-1 {
			b.WriteString(" class=\"last\"")
		}
		b.WriteString("><a href=\"/items/")
		b.Write(strconv.AppendInt(b.AvailableBuffer(), int64(it.ID), 10))
		b.WriteString("\">")
		b.Write(katana.AppendEscaped(b.AvailableBuffer(), it.Name))
		b.WriteString("</a> ")
		b.Write(strconv.AppendFloat(b.AvailableBuffer(), it.Price, 'f', -1, 64))
		b.WriteString("</li>\n")
	}
	b.WriteString("</ul>\n</body>\n</html>\n")
}

// writeTunedList is the same page with every write appended to one local
// slice: the floor no template engine reaches, reported for reference.
func writeTunedList(b *bytes.Buffer, title string, items []Item) {
	buf := b.AvailableBuffer()
	buf = append(buf, "<!DOCTYPE html>\n<html>\n<head><title>"...)
	buf = katana.AppendEscaped(buf, title)
	buf = append(buf, "</title></head>\n<body>\n<h1>"...)
	buf = katana.AppendEscaped(buf, title)
	buf = append(buf, "</h1>\n<ul>\n"...)
	for i, it := range items {
		buf = append(buf, "  <li data-n=\""...)
		buf = strconv.AppendInt(buf, int64(i+1), 10)
		buf = append(buf, '"')
		if i == len(items)-1 {
			buf = append(buf, " class=\"last\""...)
		}
		buf = append(buf, "><a href=\"/items/"...)
		buf = strconv.AppendInt(buf, int64(it.ID), 10)
		buf = append(buf, "\">"...)
		buf = katana.AppendEscaped(buf, it.Name)
		buf = append(buf, "</a> "...)
		buf = strconv.AppendFloat(buf, it.Price, 'f', -1, 64)
		buf = append(buf, "</li>\n"...)
	}
	buf = append(buf, "</ul>\n</body>\n</html>\n"...)
	b.Write(buf)
}

func BenchmarkRenderList1000(b *testing.B) {
	data := ListData{Title: "Shop", Items: items(1000)}
	w := katana.NewWriter(context.Background())
	b.ReportAllocs()
	for b.Loop() {
		w.Reset(context.Background())
		if err := List(w, data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHandWrittenList1000(b *testing.B) {
	list := items(1000)
	var buf bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		writeHandList(&buf, "Shop", list)
	}
}

func BenchmarkTunedList1000(b *testing.B) {
	list := items(1000)
	var buf bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		writeTunedList(&buf, "Shop", list)
	}
}

// A panic in a template reports the template line in its stack trace,
// through the generated /*line*/ directives.
func TestPanicPointsAtTemplate(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("no panic")
		}
		if stack := string(debug.Stack()); !strings.Contains(stack, "control/boom.katana.html:3") {
			t.Errorf("stack lacks the template line:\n%s", stack)
		}
	}()
	_ = ControlBoom(katana.NewWriter(context.Background()), ControlBoomData{Items: []string{"a"}})
}
