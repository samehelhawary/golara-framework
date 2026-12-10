package http

import (
	stderrors "errors"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/view"
)

type vpage struct{ Title string }

func vpageFn(w *katana.Writer, d vpage) error {
	d = view.Compose(w, "httptest.page", d)
	w.Raw("<h1>")
	katana.Escape(w, d.Title)
	w.Raw("</h1>")
	return w.Err()
}

func vfragFn(w *katana.Writer, d vpage) error {
	w.Raw("<main>")
	w.StartFragment("a")
	katana.Escape(w, d.Title)
	w.StopFragment()
	w.StartFragment("b")
	w.Raw("<b>b</b>")
	w.StopFragment()
	w.Raw("</main>")
	return w.Err()
}

var errView = stderrors.New("view failed")

func vfailFn(w *katana.Writer, _ vpage) error {
	w.Raw("half")
	return errView
}

type errPage struct {
	Status  int
	Message string
	Error   error
}

func errPageFn(w *katana.Writer, d errPage) error {
	w.Raw("custom ")
	katana.Escape(w, d.Status)
	w.Raw(" ")
	katana.Escape(w, d.Message)
	return w.Err()
}

func errPageFromMap(m map[string]any) (errPage, error) {
	d := errPage{}
	d.Status, _ = m["status"].(int)
	d.Message, _ = m["message"].(string)
	d.Error, _ = m["error"].(error)
	return d, nil
}

func plainErrFn(w *katana.Writer, _ struct{}) error {
	w.Raw("server trouble")
	return nil
}

func init() {
	view.Register(
		view.Typed(view.Binding[vpage]{Name: "httptest.page", Func: vpageFn}),
		view.Typed(view.Binding[vpage]{Name: "httptest.frag", Func: vfragFn}),
		view.Typed(view.Binding[vpage]{Name: "httptest.fail", Func: vfailFn}),
		view.Typed(view.Binding[errPage]{Name: "errors.404", Func: errPageFn, FromMap: errPageFromMap}),
		view.Typed(view.Binding[errPage]{Name: "errors.4xx", Func: errPageFn, FromMap: errPageFromMap}),
		view.Typed(view.Binding[struct{}]{Name: "errors.5xx", Func: plainErrFn}),
	)
}

func TestCtxView(t *testing.T) {
	c, w := newCtx(t, req("GET", "/", nil))
	if err := c.View(0, "httptest.page", vpage{"<hi>"}); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || w.Body.String() != "<h1>&lt;hi&gt;</h1>" || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("View = %d %q %v", w.Code, w.Body.String(), w.Header())
	}

	c, w = newCtx(t, req("GET", "/", nil))
	if err := c.Status(201).View(0, "httptest.page", nil); err != nil || w.Code != 201 {
		t.Errorf("status from Status: %d, %v", w.Code, err)
	}

	// A failed render sends nothing and returns the error.
	c, w = newCtx(t, req("GET", "/", nil))
	if err := c.View(200, "httptest.fail", nil); !stderrors.Is(err, errView) || c.W.Written() || w.Body.Len() != 0 {
		t.Errorf("failed render: %v, written %v, %q", err, c.W.Written(), w.Body.String())
	}
	c, _ = newCtx(t, req("GET", "/", nil))
	if err := c.View(200, "httptest.nope", nil); !stderrors.Is(err, view.ErrNotFound) || c.W.Written() {
		t.Errorf("missing view: %v", err)
	}

	// Typed rendering of a view function.
	c, w = newCtx(t, req("GET", "/", nil))
	if err := RenderView(c, 202, vpageFn, vpage{"typed"}); err != nil || w.Code != 202 || w.Body.String() != "<h1>typed</h1>" {
		t.Errorf("RenderView = %d %q %v", w.Code, w.Body.String(), err)
	}
}

func TestCtxViewFragment(t *testing.T) {
	c, w := newCtx(t, req("GET", "/", nil, "HX-Request", "true"))
	if err := c.ViewFragment(0, "httptest.frag", vpage{"<t>"}, "b", "a"); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != "<b>b</b>&lt;t&gt;" || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("fragments = %q", w.Body.String())
	}
	c, w = newCtx(t, req("GET", "/", nil))
	if err := RenderViewFragment(c, 200, vfragFn, vpage{"x"}, "a"); err != nil || w.Body.String() != "x" {
		t.Errorf("RenderViewFragment = %q, %v", w.Body.String(), err)
	}
	c, _ = newCtx(t, req("GET", "/", nil))
	if err := c.ViewFragment(200, "httptest.frag", nil, "zz"); !stderrors.Is(err, view.ErrFragmentNotFound) || c.W.Written() {
		t.Errorf("missing fragment = %v", err)
	}
	c, _ = newCtx(t, req("GET", "/", nil))
	if err := c.ViewFragment(200, "httptest.frag", nil); !stderrors.Is(err, view.ErrFragmentNotFound) || c.W.Written() {
		t.Errorf("no fragments = %v", err)
	}
	c, _ = newCtx(t, req("GET", "/", nil))
	if err := c.ViewFragment(200, "httptest.fail", nil, "a"); !stderrors.Is(err, errView) || c.W.Written() {
		t.Errorf("failed fragment render = %v", err)
	}
}

// Source: FoundationExceptionsHandlerTest (errors::{status} views, then errors::4xx / errors::5xx)
func TestViewErrorPages(t *testing.T) {
	rc := renderCase{o: RenderOptions{View: ViewErrorPages}}
	status, body, hdr := renderWith(t, rc, errors.HTTP(404, ""))
	if status != 404 || body != "custom 404 Not Found" || hdr.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("404 page = %d %q", status, body)
	}
	status, body, _ = renderWith(t, rc, errors.HTTP(403, "Members only"))
	if status != 403 || body != "custom 403 Members only" {
		t.Errorf("4xx fallback = %d %q", status, body)
	}
	// errors.5xx takes no map data: it renders with its defaults.
	status, body, _ = renderWith(t, rc, stderrors.New("db down"))
	if status != 500 || body != "server trouble" {
		t.Errorf("5xx = %d %q", status, body)
	}
	// No view for 1xx-3xx statuses: the built-in page.
	c, w := newCtx(t, req("GET", "/", nil))
	if ok, err := ViewErrorPages(c, 302, nil); ok || err != nil || w.Body.Len() != 0 {
		t.Errorf("302 = %v %v", ok, err)
	}
	// JSON requests never reach the view.
	status, body, _ = renderWith(t, renderCase{o: rc.o, accept: "application/json"}, errors.HTTP(404, ""))
	if status != 404 || !strings.HasPrefix(body, "{") {
		t.Errorf("json = %d %q", status, body)
	}
}

// registerFailingErrorView registers errors.418 once: the registry is
// process-wide.
var registerFailingErrorView = sync.OnceFunc(func() {
	view.Register(view.Typed(view.Binding[vpage]{Name: "errors.418", Func: vfailFn}))
})

func TestViewErrorPageFailure(t *testing.T) {
	registerFailingErrorView()
	status, body, _ := renderWith(t, renderCase{o: RenderOptions{View: ViewErrorPages}}, errors.HTTP(418, ""))
	if status != 418 || strings.Contains(body, "half") || !strings.Contains(body, "<!DOCTYPE html>") {
		t.Errorf("failing error view = %d %q", status, body)
	}
}
