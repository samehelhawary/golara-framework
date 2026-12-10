package katana

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func newW() *Writer { return NewWriter(context.Background()) }

func yield(w *Writer, name string, def ...any) string {
	start := w.Len()
	w.Yield(name, def...)
	out := string(w.buf[start:])
	w.Truncate(start)
	return out
}

// Source: ViewFactoryTest::testYieldDefault, testYieldDefaultIsEscaped, testYieldDefaultViewIsNotEscapedTwice, testEmptyStringIsReturnedForNonSections
func TestYieldDefault(t *testing.T) {
	w := newW()
	if got := yield(w, "foo", "hi"); got != "hi" {
		t.Errorf("default = %q", got)
	}
	if got := yield(w, "foo", "<p>hi</p>"); got != "&lt;p&gt;hi&lt;/p&gt;" {
		t.Errorf("escaped default = %q", got)
	}
	if got := yield(w, "foo", HTML("<p>hi</p>&lt;p&gt;")); got != "<p>hi</p>&lt;p&gt;" {
		t.Errorf("html default = %q", got)
	}
	if got := yield(w, "foo"); got != "" {
		t.Errorf("non-section = %q", got)
	}
	if w.state != nil {
		t.Error("yield allocated state")
	}
}

// Source: ViewFactoryTest::testBasicSectionHandling, testBasicSectionDefault, testBasicSectionDefaultIsEscaped, testBasicSectionDefaultViewIsNotEscapedTwice, testInjectStartsSectionWithContent
func TestBasicSections(t *testing.T) {
	w := newW()
	w.Raw("before|")
	w.StartSection("foo")
	w.Raw("hi")
	if name := w.StopSection(false); name != "foo" {
		t.Errorf("StopSection = %q", name)
	}
	if w.String() != "before|" || yield(w, "foo") != "hi" {
		t.Errorf("output %q, section %q", w.String(), yield(w, "foo"))
	}
	w.SetSection("bar", "hi")
	w.SetSection("esc", "<p>hi</p>")
	w.SetSection("html", HTML("<p>hi</p>"))
	if yield(w, "bar") != "hi" || yield(w, "esc") != "&lt;p&gt;hi&lt;/p&gt;" || yield(w, "html") != "<p>hi</p>" {
		t.Errorf("inline sections %q %q %q", yield(w, "bar"), yield(w, "esc"), yield(w, "html"))
	}
}

// Source: ViewFactoryTest::testSectionExtending, testSectionMultipleExtending
func TestSectionExtending(t *testing.T) {
	ph := ParentPlaceholder("foo")
	w := newW()
	w.StartSection("foo")
	w.Raw("hi " + ph)
	w.StopSection(false)
	w.StartSection("foo")
	w.Raw("there")
	w.StopSection(false)
	if got := yield(w, "foo"); got != "hi there" {
		t.Errorf("extending = %q", got)
	}

	w = newW()
	w.StartSection("foo")
	w.Raw("hello " + ph + " nice to see you " + ph)
	w.StopSection(false)
	w.StartSection("foo")
	w.Raw("my ")
	w.Parent()
	w.StopSection(false)
	w.StartSection("foo")
	w.Raw("friend")
	w.StopSection(false)
	if got := yield(w, "foo"); got != "hello my friend nice to see you my friend" {
		t.Errorf("multiple extending = %q", got)
	}
	// Overwrite replaces; a lone placeholder is removed on yield; @@parent
	// survives as @parent.
	w.StartSection("foo")
	w.Raw("new ")
	w.Parent()
	w.Raw(" @@parent")
	w.StopSection(true)
	if got := yield(w, "foo"); got != "new  @parent" {
		t.Errorf("overwrite = %q", got)
	}
	if ParentPlaceholder("a") == ParentPlaceholder("b") || !strings.HasPrefix(ParentPlaceholder("a"), "##parent-placeholder-") {
		t.Error("placeholders")
	}
	fresh := newW()
	fresh.Parent()
	if fresh.String() != ParentPlaceholder("") {
		t.Errorf("parent without a section = %q", fresh.String())
	}
}

// Source: ViewFactoryTest::testSessionAppending, testYieldSectionStopsAndYields
func TestAppendAndShow(t *testing.T) {
	w := newW()
	w.StartSection("foo")
	w.Raw("hi")
	if w.AppendSection() != "foo" {
		t.Error("append name")
	}
	w.StartSection("foo")
	w.Raw("there")
	w.AppendSection()
	if got := yield(w, "foo"); got != "hithere" {
		t.Errorf("append = %q", got)
	}
	w = newW()
	w.StartSection("foo")
	w.Raw("hi")
	w.YieldSection()
	if w.String() != "hi" {
		t.Errorf("show = %q", w.String())
	}
	w.YieldSection() // nothing open: nothing written
	if w.String() != "hi" || w.Err() != nil {
		t.Errorf("show without a section = %q, %v", w.String(), w.Err())
	}
}

// Source: ViewFactoryTest::testSectionFlushing, testHasSection, testSectionMissing, testGetSection
func TestSectionQueries(t *testing.T) {
	w := newW()
	if w.HasSection("foo") || w.SectionFilled("foo") {
		t.Error("empty writer has sections")
	}
	if _, ok := w.Section("foo"); ok {
		t.Error("Section on empty writer")
	}
	w.StartSection("foo")
	w.Raw("hi")
	w.StopSection(false)
	w.SetSection("blank", " \n ")
	if !w.HasSection("foo") || w.HasSection("bar") || !w.HasSection("blank") {
		t.Error("HasSection")
	}
	if !w.SectionFilled("foo") || w.SectionFilled("blank") || w.SectionFilled("bar") {
		t.Error("SectionFilled (@hasSection / @sectionMissing)")
	}
	if s, ok := w.Section("foo"); !ok || s != "hi" {
		t.Errorf("Section = %q, %v", s, ok)
	}
	if _, ok := w.Section("bar"); ok {
		t.Error("Section of a missing section")
	}
	w.FlushSections()
	if w.HasSection("foo") {
		t.Error("flush")
	}
	(&Writer{}).FlushSections()
}

// Source: ViewFactoryTest::testExtraStopSectionCallThrowsException, testExtraAppendSectionCallThrowsException
func TestUnbalancedStops(t *testing.T) {
	for name, stop := range map[string]func(w *Writer){
		"stop":     func(w *Writer) { w.StopSection(false) },
		"append":   func(w *Writer) { w.AppendSection() },
		"push":     func(w *Writer) { w.StopPush() },
		"prepend":  func(w *Writer) { w.StopPrepend() },
		"fragment": func(w *Writer) { w.StopFragment() },
	} {
		w := newW()
		w.StartSection("foo")
		w.StopSection(false)
		stop(w)
		if w.Err() == nil || !strings.Contains(w.Err().Error(), "without first starting one") {
			t.Errorf("%s: err = %v", name, w.Err())
		}
	}
	w := newW()
	w.StopSection(false)
	if !errors.Is(w.Err(), errStopSection) {
		t.Errorf("err = %v", w.Err())
	}
}

func stack(w *Writer, name string, def ...any) string {
	start := w.Len()
	w.Stack(name, def...)
	out := string(w.buf[start:])
	w.Truncate(start)
	return out
}

// Source: ViewFactoryTest::testSingleStackPush, testMultipleStackPush, testSingleStackPrepend, testMultipleStackPrepend
func TestStacks(t *testing.T) {
	w := newW()
	if stack(w, "foo") != "" || stack(w, "foo", "<d>") != "<d>" || w.HasStack("foo") {
		t.Error("empty stack")
	}
	w.StartPush("foo")
	w.Raw("hi")
	w.StopPush()
	if got := stack(w, "foo"); got != "hi" || w.String() != "" {
		t.Errorf("single push = %q (output %q)", got, w.String())
	}
	w.StartPush("foo")
	w.Raw(", Hello!")
	w.StopPush()
	if got := stack(w, "foo"); got != "hi, Hello!" {
		t.Errorf("multiple push = %q", got)
	}

	w = newW()
	w.StartPrepend("foo")
	w.Raw(", Hello!")
	w.StopPrepend()
	if got := stack(w, "foo"); got != ", Hello!" {
		t.Errorf("single prepend = %q", got)
	}
	w.StartPrepend("foo")
	w.Raw("hi")
	w.StopPrepend()
	if got := stack(w, "foo"); got != "hi, Hello!" {
		t.Errorf("multiple prepend = %q", got)
	}
	w.StartPush("foo")
	w.Raw("!")
	w.StopPush()
	w.PushValue("foo", HTML("<p>"))
	w.PrependValue("foo", "<")
	if got := stack(w, "foo", "unused"); got != "<hi, Hello!!<p>" || !w.HasStack("foo") {
		t.Errorf("mixed = %q", got)
	}
	w.FlushStacks()
	if w.HasStack("foo") {
		t.Error("flush stacks")
	}
	(&Writer{}).FlushStacks()
	w.PrependValue("only", "x")
	if !w.HasStack("only") || stack(w, "only") != "x" {
		t.Error("prepend-only stack")
	}
}

// Source: ViewFactoryTest::testRenderingOnceChecks
func TestOnce(t *testing.T) {
	w := newW()
	if !w.Once("foo") || w.Once("foo") || !w.Once("bar") {
		t.Error("Once")
	}
	w.Reset(context.Background())
	if !w.Once("foo") {
		t.Error("Reset does not forget once ids")
	}
}

// Source: ViewFactoryTest::testBasicFragmentHandling
func TestFragments(t *testing.T) {
	w := newW()
	w.StartFragment("foo")
	w.Raw("hi")
	w.StopFragment()
	if w.String() != "hi" {
		t.Errorf("fragment output = %q", w.String())
	}
	if _, ok := w.Fragment("foo"); ok {
		t.Error("fragment recorded without collecting")
	}
	if _, ok := newW().Fragment("x"); ok {
		t.Error("Fragment on a fresh writer")
	}

	w = newW()
	w.CollectFragments()
	w.StartFragment("outer")
	w.Raw("a")
	w.StartFragment("inner")
	w.Raw("b")
	w.StopFragment()
	w.Raw("c")
	w.StopFragment()
	if f, _ := w.Fragment("outer"); f != "abc" {
		t.Errorf("outer = %q", f)
	}
	if f, _ := w.Fragment("inner"); f != "b" {
		t.Errorf("inner = %q", f)
	}

	w = newW()
	w.CollectFragments("inner")
	w.StartFragment("outer")
	w.StartFragment("inner")
	w.Raw("b")
	w.StopFragment()
	w.StopFragment()
	if _, ok := w.Fragment("outer"); ok {
		t.Error("uncollected fragment recorded")
	}
	if f, ok := w.Fragment("inner"); !ok || f != "b" {
		t.Errorf("inner = %q", f)
	}
}

// A writer that renders no layout features allocates no state.
func TestStateIsLazy(t *testing.T) {
	w := newW()
	w.Raw("x")
	_ = w.HasSection("a")
	_ = w.HasStack("a")
	w.Stack("a")
	w.Yield("a")
	if w.state != nil {
		t.Error("state allocated by reads")
	}
	w.StartSection("a")
	if w.state == nil {
		t.Error("state not allocated")
	}
	w.Reset(context.Background())
	if w.state != nil {
		t.Error("Reset kept state")
	}
	// A capture whose start was truncated away yields nothing.
	w.StartSection("x")
	w.Raw("abc")
	w.Truncate(0)
	w.st().sectionStack[0].start = 5
	w.StopSection(false)
	if got := yield(w, "x"); got != "" {
		t.Errorf("stale capture = %q", got)
	}
	w.StartFragment("f")
	w.CollectFragments()
	w.st().fragmentStack[0].start = 99
	w.StopFragment()
	if _, ok := w.Fragment("f"); ok {
		t.Error("stale fragment recorded")
	}
}
