package http

import (
	"encoding/json"
	stderrors "errors"
	stdhttp "net/http"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
)

type renderCase struct {
	h      *errors.Handler
	o      RenderOptions
	accept string
}

func renderWith(t *testing.T, rc renderCase, err error) (int, string, stdhttp.Header) {
	t.Helper()
	r := req("GET", "/path", nil)
	if rc.accept != "" {
		r.Header.Set("Accept", rc.accept)
	}
	r.Header.Set("Cookie", "secret=1")
	c, w := newCtx(t, r)
	RenderError(c, rc.h, err, rc.o)
	return w.Code, w.Body.String(), w.Header()
}

func decodeJSON(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("body %q: %v", body, err)
	}
	return m
}

func TestRenderJSON(t *testing.T) {
	jsonReq := renderCase{accept: "application/json"}

	// Source: FoundationExceptionsHandlerTest::testReturnsJsonWithoutStackTraceWhenAjaxRequestAndDebugFalseAndExceptionMessageIsMasked
	status, body, _ := renderWith(t, jsonReq, stderrors.New("This error message should not be visible"))
	if m := decodeJSON(t, body); status != 500 || m["message"] != "Server Error" || len(m) != 1 {
		t.Errorf("masked = %d %v", status, m)
	}

	// Source: ...AndHttpExceptionErrorIsShown
	status, body, hdr := renderWith(t, jsonReq, errors.HTTP(403, "My custom error message").WithHeader("X-Reason", "policy"))
	if m := decodeJSON(t, body); status != 403 || m["message"] != "My custom error message" || hdr.Get("X-Reason") != "policy" {
		t.Errorf("http error = %d %v %v", status, m, hdr)
	}

	// Source: testReturnsJsonWithStackTraceWhenAjaxRequestAndDebugTrue
	debug := renderCase{accept: "application/json", o: RenderOptions{Debug: true}}
	_, body, _ = renderWith(t, debug, errors.NewPanicError("My custom error message"))
	m := decodeJSON(t, body)
	if m["message"] != "panic: My custom error message" || m["exception"] != "*errors.PanicError" {
		t.Errorf("debug = %v", m)
	}
	if trace, _ := m["trace"].([]any); len(trace) == 0 {
		t.Error("debug JSON of a panic should include the stack")
	}
	_, body, _ = renderWith(t, debug, stderrors.New("plain"))
	if m := decodeJSON(t, body); m["message"] != "plain" || len(m["trace"].([]any)) != 0 {
		t.Errorf("debug plain = %v", m)
	}
}

func TestRenderHTML(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		want   string
		absent string
	}{
		{errors.HTTP(404, "secret detail"), 404, "Not Found", "secret detail"},
		{errors.HTTP(403, "You shall not pass"), 403, "You shall not pass", ""},
		{errors.HTTP(403), 403, "Forbidden", ""},
		{errors.HTTP(419), 419, "Page Expired", ""},
		{errors.HTTP(503), 503, "Service Unavailable", ""},
		{stderrors.New("db password is hunter2"), 500, "Server Error", "hunter2"},
	} {
		status, body, hdr := renderWith(t, renderCase{}, tt.err)
		if status != tt.status || !strings.Contains(body, tt.want) || (tt.absent != "" && strings.Contains(body, tt.absent)) {
			t.Errorf("%v: %d, body missing %q or leaking %q", tt.err, status, tt.want, tt.absent)
		}
		if !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
			t.Errorf("%v: Content-Type %q", tt.err, hdr.Get("Content-Type"))
		}
	}

	// The debug page is used only for errors without an HTTP status.
	debug := renderCase{o: RenderOptions{Debug: true}}
	_, body, _ := renderWith(t, debug, errors.Join(stderrors.New("outer"), stderrors.New("inner")))
	// The page shows source around the frames, this test's included, so
	// the leak check looks at the header's table cell.
	if !strings.Contains(body, "outer") || !strings.Contains(body, "[redacted]") || strings.Contains(body, "<td>secret=1") {
		t.Errorf("debug page missing details or leaking cookies")
	}
	_, body, _ = renderWith(t, debug, errors.NewPanicError("kaboom"))
	if !strings.Contains(body, "panic: kaboom") || !strings.Contains(body, "Stack") {
		t.Error("debug page should show the panic and its stack")
	}
	_, body, _ = renderWith(t, debug, errors.HTTP(404, "detail"))
	if !strings.Contains(body, "Not Found") || strings.Contains(body, "Request headers") {
		t.Error("HTTP errors use the error page even in debug")
	}
	wrapped := errors.HTTP(400).Wrap(stderrors.New("cause"))
	if _, body, _ = renderWith(t, debug, wrapped); !strings.Contains(body, "Bad Request") {
		t.Errorf("wrapped HTTP error = %q", body)
	}
}

type selfRendering struct{ declines bool }

func (e *selfRendering) Error() string { return "self" }
func (e *selfRendering) Render(c *Ctx) error {
	if e.declines {
		return nil
	}
	return c.String(418, "rendered by the error")
}

type paymentError struct{ reason string }

func (e *paymentError) Error() string { return "payment: " + e.reason }

func TestRenderCallbacks(t *testing.T) {
	// Source: testReturnsResponseFromRenderableException
	if status, body, _ := renderWith(t, renderCase{}, &selfRendering{}); status != 418 || body != "rendered by the error" {
		t.Errorf("self rendering = %d %q", status, body)
	}
	if status, _, _ := renderWith(t, renderCase{}, &selfRendering{declines: true}); status != 500 {
		t.Errorf("declining self renderer = %d", status)
	}

	// Source: testReturnsCustomResponseFromRenderableCallback
	h := errors.NewHandler(nil)
	Render(h, func(c *Ctx, err *paymentError) error {
		if err.reason == "skip" {
			return nil // declines
		}
		if err.reason == "fail" {
			return errors.HTTP(409)
		}
		return c.JSON(402, map[string]string{"reason": err.reason})
	})
	if status, body, _ := renderWith(t, renderCase{h: h}, &paymentError{"card declined"}); status != 402 || !strings.Contains(body, "card declined") {
		t.Errorf("callback = %d %q", status, body)
	}
	if status, _, _ := renderWith(t, renderCase{h: h}, &paymentError{"skip"}); status != 500 {
		t.Errorf("declined callback = %d", status)
	}
	if status, _, _ := renderWith(t, renderCase{h: h}, &paymentError{"fail"}); status != 409 {
		t.Errorf("callback returning an error = %d", status)
	}

	// Source: testReturnsResponseFromMappedRenderableException
	errors.Map(h, func(e *selfRendering) error { return &paymentError{"mapped"} })
	if status, body, _ := renderWith(t, renderCase{h: h}, &selfRendering{}); status != 402 || !strings.Contains(body, "mapped") {
		t.Errorf("mapped = %d %q", status, body)
	}

	// HttpResponseException
	resp := AbortWith(func(c *Ctx) error { return c.String(202, "accepted anyway") })
	if status, body, _ := renderWith(t, renderCase{}, resp); status != 202 || body != "accepted anyway" || resp.Error() == "" {
		t.Errorf("AbortWith = %d %q", status, body)
	}
}

func TestShouldRenderJSONWhenAndRespond(t *testing.T) {
	// Source: testShouldReturnJsonWhen
	h := errors.NewHandler(nil)
	ShouldRenderJSONWhen(h, func(c *Ctx, err error) bool { return strings.HasPrefix(c.Path(), "path") })
	if _, body, _ := renderWith(t, renderCase{h: h}, errors.HTTP(404)); !strings.HasPrefix(body, "{") {
		t.Errorf("forced JSON = %q", body)
	}

	Respond(h, func(c *Ctx, err error, render func() error) error {
		if errors.StatusOf(err) == 419 {
			return c.Redirect(302, "/login")
		}
		if errors.StatusOf(err) == 418 {
			return errors.HTTP(400)
		}
		c.SetHeader("X-Rendered", "yes")
		return render()
	})
	if status, _, hdr := renderWith(t, renderCase{h: h}, errors.HTTP(419)); status != 302 || hdr.Get("Location") != "/login" {
		t.Errorf("respond replacement = %d %v", status, hdr)
	}
	if _, _, hdr := renderWith(t, renderCase{h: h}, errors.HTTP(404)); hdr.Get("X-Rendered") != "yes" {
		t.Error("respond wrapper did not run")
	}
	if status, _, _ := renderWith(t, renderCase{h: h}, errors.HTTP(418)); status != 400 {
		t.Errorf("respond returning an error = %d", status)
	}
}

func TestRenderView(t *testing.T) {
	// Source: testItReturnsSpecificErrorViewIfExists / testItReturnsNullIfNoErrorViewExists
	view := func(c *Ctx, status int, err error) (bool, error) {
		switch status {
		case 404:
			return true, c.HTML(404, "custom 404 view")
		case 500:
			return false, errors.New("view failed")
		}
		return false, nil
	}
	o := renderCase{o: RenderOptions{View: view}}
	if _, body, _ := renderWith(t, o, errors.HTTP(404)); body != "custom 404 view" {
		t.Errorf("view = %q", body)
	}
	if _, body, _ := renderWith(t, o, errors.HTTP(410)); !strings.Contains(body, "Gone") {
		t.Errorf("fallback = %q", body)
	}
	// Source: testItDoesNotCrashIfErrorViewThrowsWhileRendering
	if status, body, _ := renderWith(t, o, errors.HTTP(500)); status != 500 || !strings.Contains(body, "Server Error") {
		t.Errorf("failing view = %d %q", status, body)
	}
}

func TestRenderSkipsWrittenAndNil(t *testing.T) {
	c, w := newCtx(t, req("GET", "/", nil))
	_ = c.String(200, "already")
	RenderError(c, nil, errors.HTTP(500), RenderOptions{})
	RenderError(c, nil, nil, RenderOptions{})
	if w.Code != 200 || w.Body.String() != "already" {
		t.Errorf("got %d %q", w.Code, w.Body.String())
	}
}

func TestHandlerRenderHooksIgnoreOtherContexts(t *testing.T) {
	h := errors.NewHandler(nil)
	Render(h, func(*Ctx, *paymentError) error { return nil })
	ShouldRenderJSONWhen(h, func(*Ctx, error) bool { return true })
	Respond(h, func(*Ctx, error, func() error) error { return nil })
	ctx := t.Context()
	if handled, _ := h.Renderers()[0](ctx, &paymentError{}); handled {
		t.Error("renderer should ignore a non-Ctx context")
	}
	if h.RenderJSONWhen()(ctx, nil) {
		t.Error("JSON callback should be false for a non-Ctx context")
	}
	called := false
	_ = h.Responder()(ctx, nil, func() error { called = true; return nil })
	if !called {
		t.Error("responder should fall back to render")
	}
	h.DontFlash("secret", "password")
	if keys := h.DontFlashKeys(); len(keys) != 4 {
		t.Errorf("DontFlashKeys = %v", keys)
	}
}

type handlerProbe struct{ got *errors.Handler }

func (p *handlerProbe) Error() string { return "probe" }
func (p *handlerProbe) Render(c *Ctx) error {
	p.got = ErrorHandler(c)
	if ErrorWantsJSON(c, p) {
		return c.String(200, "json")
	}
	return c.String(200, "html")
}

func TestErrorHandlerVisibleToRenderers(t *testing.T) {
	h := errors.NewHandler(nil)
	ShouldRenderJSONWhen(h, func(*Ctx, error) bool { return true })
	p := &handlerProbe{}
	if _, body, _ := renderWith(t, renderCase{h: h}, p); p.got != h || body != "json" {
		t.Errorf("handler = %v, body %q", p.got, body)
	}
	p2 := &handlerProbe{}
	if _, body, _ := renderWith(t, renderCase{}, p2); p2.got != nil || body != "html" {
		t.Errorf("without handler: %v %q", p2.got, body)
	}
}

// Render callbacks run before an error's own Render method, so an
// application can replace the response of a self-rendering error; a
// callback that declines leaves the error to render itself.
func TestRenderCallbacksBeforeSelfRendering(t *testing.T) {
	h := errors.NewHandler(nil)
	seen := 0
	Render(h, func(c *Ctx, err *selfRendering) error {
		seen++
		if c.R.Header.Get("X-Decline") != "" {
			return nil
		}
		return c.String(409, "rendered by the callback")
	})
	c, w := newCtx(t, req("GET", "/path", nil))
	RenderError(c, h, &selfRendering{}, RenderOptions{})
	if w.Code != 409 || w.Body.String() != "rendered by the callback" || seen != 1 {
		t.Errorf("callback over self rendering = %d %q (callback ran %d times)", w.Code, w.Body.String(), seen)
	}

	r := req("GET", "/path", nil)
	r.Header.Set("X-Decline", "1")
	c, w = newCtx(t, r)
	RenderError(c, h, &selfRendering{}, RenderOptions{})
	if w.Code != 418 || w.Body.String() != "rendered by the error" || seen != 2 {
		t.Errorf("declined callback = %d %q (callback ran %d times)", w.Code, w.Body.String(), seen)
	}

	// A callback for another type leaves self-rendering errors alone, and
	// both declining ends in the default rendering.
	h = errors.NewHandler(nil)
	Render(h, func(c *Ctx, err *paymentError) error { return c.String(402, "payment") })
	if status, body, _ := renderWith(t, renderCase{h: h}, &selfRendering{}); status != 418 || body != "rendered by the error" {
		t.Errorf("unrelated callback = %d %q", status, body)
	}
	resp := AbortWith(func(c *Ctx) error { return c.String(202, "accepted anyway") })
	if status, body, _ := renderWith(t, renderCase{h: h}, resp); status != 202 || body != "accepted anyway" {
		t.Errorf("AbortWith with an unrelated callback = %d %q", status, body)
	}
	Render(h, func(c *Ctx, err *selfRendering) error { return nil })
	if status, _, _ := renderWith(t, renderCase{h: h}, &selfRendering{declines: true}); status != 500 {
		t.Errorf("both declining = %d", status)
	}
	// An error returned by the callback is rendered in place of the
	// original, without the original's own Render.
	h = errors.NewHandler(nil)
	Render(h, func(c *Ctx, err *selfRendering) error { return errors.HTTP(410) })
	if status, _, _ := renderWith(t, renderCase{h: h}, &selfRendering{}); status != 410 {
		t.Errorf("callback returning an error = %d", status)
	}
}
