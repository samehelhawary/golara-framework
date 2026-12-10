package view

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

var errBoom = errors.New("boom")

func fragmented(w *katana.Writer, d pageData) error {
	d = Compose(w, "frag", d)
	w.Raw("<html>")
	w.StartFragment("title")
	w.Raw("<h1>")
	katana.Escape(w, d.Title)
	w.Raw("</h1>")
	w.StopFragment()
	w.StartFragment("body")
	w.Raw("<p>body</p>")
	w.StopFragment()
	w.Raw("</html>")
	return w.Err()
}

func failing(w *katana.Writer, _ pageData) error {
	w.Raw("partial")
	return errBoom
}

func failingLate(w *katana.Writer, _ pageData) error {
	w.Raw("partial")
	w.Fail(errBoom)
	return nil
}

// Source: ViewTest::testRenderProperlyRendersView, ViewFactoryTest::testMakeCreatesNewViewInstanceWithProperPathAndEngine,
// testMakeWithSlashAndDot, testNamespacedViewNamesAreNormalizedProperly
func TestRender(t *testing.T) {
	reset(t)
	Register(Typed(Binding[pageData]{Name: "pages.home", Func: page}),
		Typed(Binding[pageData]{Name: "bad", Func: failing}),
		Typed(Binding[pageData]{Name: "late", Func: failingLate}))
	ctx := context.Background()
	var buf bytes.Buffer
	if err := Render(ctx, &buf, "pages/home", pageData{"<x>"}); err != nil || buf.String() != "<h1>&lt;x&gt;</h1>" {
		t.Fatalf("Render = %q, %v", buf.String(), err)
	}
	for _, name := range []string{"bad", "late"} {
		buf.Reset()
		if err := Render(ctx, &buf, name, nil); !errors.Is(err, errBoom) || buf.Len() != 0 {
			t.Errorf("%s: failed render wrote %q, %v", name, buf.String(), err)
		}
	}
	if err := Render(ctx, &buf, "missing", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing = %v", err)
	}
	if err := Render(ctx, failWriter{}, "pages.home", nil); err == nil {
		t.Error("write error not returned")
	}
	s, err := RenderString(ctx, "pages.home", pageData{"s"})
	if err != nil || s != "<h1>s</h1>" {
		t.Errorf("RenderString = %q, %v", s, err)
	}
	if _, err := RenderString(ctx, "bad", nil); !errors.Is(err, errBoom) {
		t.Errorf("RenderString error = %v", err)
	}
	buf.Reset()
	if err := RenderFunc(ctx, &buf, page, pageData{"f"}); err != nil || buf.String() != "<h1>f</h1>" {
		t.Errorf("RenderFunc = %q, %v", buf.String(), err)
	}
}

// Source: ViewFactoryTest::testBasicFragmentHandling; the fragment() / fragments() responses
func TestRenderFragment(t *testing.T) {
	reset(t)
	Register(Typed(Binding[pageData]{Name: "frag", Func: fragmented}))
	ctx := context.Background()
	var buf bytes.Buffer
	if err := RenderFragment(ctx, &buf, "frag", pageData{"T"}, "body", "title"); err != nil || buf.String() != "<p>body</p><h1>T</h1>" {
		t.Fatalf("RenderFragment = %q, %v", buf.String(), err)
	}
	buf.Reset()
	if err := RenderFuncFragment(ctx, &buf, fragmented, pageData{"T"}, "title"); err != nil || buf.String() != "<h1>T</h1>" {
		t.Errorf("RenderFuncFragment = %q, %v", buf.String(), err)
	}
	buf.Reset()
	if err := RenderFragment(ctx, &buf, "frag", nil, "nope"); !errors.Is(err, ErrFragmentNotFound) || buf.Len() != 0 {
		t.Errorf("missing fragment = %q, %v", buf.String(), err)
	}
	if err := RenderFragment(ctx, &buf, "frag", nil); !errors.Is(err, ErrFragmentNotFound) {
		t.Errorf("no fragment names = %v", err)
	}
	if err := RenderFragment(ctx, failWriter{}, "frag", nil, "body"); err == nil {
		t.Error("write error not returned")
	}
	if err := RenderFragment(ctx, &buf, "missing", nil, "body"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing view = %v", err)
	}
}

func BenchmarkRenderByName(b *testing.B) {
	old := registry.Load()
	registry.Store(nil)
	defer registry.Store(old)
	Register(Typed(Binding[pageData]{Name: "pages.home", Func: page}))
	ctx := context.Background()
	var buf bytes.Buffer
	d := pageData{Title: "hello"}
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		_ = Render(ctx, &buf, "pages.home", d)
	}
}
