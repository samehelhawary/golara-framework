package http

import (
	stderrors "errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http/internal/debugpage"
)

// recoveredPanic panics in failingHandler and returns the *errors.PanicError
// the kernel would build when recovering it.
func recoveredPanic() (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = errors.NewPanicError(v)
		}
	}()
	failingHandler()
	return nil
}

func failingHandler() { panic("disk <full>") } // the line the page highlights

// tracedError records where it was created, as an error type can to give
// the debug page a stack.
type tracedError struct{ pcs []uintptr }

func newTracedError() *tracedError {
	pcs := make([]uintptr, 32)
	return &tracedError{pcs: pcs[:runtime.Callers(1, pcs)]}
}

func (e *tracedError) Error() string      { return "traced" }
func (e *tracedError) Callers() []uintptr { return e.pcs }

func renderDebug(t *testing.T, err error, o RenderOptions, setup func(c *Ctx)) string {
	t.Helper()
	o.Debug = true
	r := formReq("POST", "/posts/7?page=2&api_token=abc123", "title=Hello&password=hunter2&card[secret]=4242")
	r.Header.Set("Authorization", "Bearer s3cr3t")
	r.Header.Set("Cookie", "session=c00kie")
	r.Header.Set("X-Csrf-Token", "csrf-value")
	r.Header.Set("X-Api-Key", "k3y")
	r.Header.Set("X-Request-Id", "req-1")
	c, w := newCtx(t, r)
	if setup != nil {
		setup(c)
	}
	RenderError(c, nil, err, o)
	if w.Code != 500 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("status %d, Content-Type %q", w.Code, w.Header().Get("Content-Type"))
	}
	return w.Body.String()
}

func TestDebugPagePanic(t *testing.T) {
	body := renderDebug(t, recoveredPanic(), RenderOptions{
		AppName: "Shop", Environment: "local", Version: "v9.9.9", Editor: "vscode",
		User: func(*Ctx) string { return "user-42" },
		Queries: func(*Ctx) []DebugQuery {
			return []DebugQuery{{Connection: "sqlite", SQL: "select * from posts where id = ?", Bindings: []any{7}, Time: 2 * time.Millisecond}}
		},
	}, func(c *Ctx) {
		c.setRoute(fakeRoute{name: "posts.update", uri: "/posts/{post}"})
		c.addParam("post", "7")
		_ = c.Input("title") // parses the body
	})

	for _, want := range []string{
		"*errors.PanicError", "panic: disk &lt;full&gt;", "env: local", "framework v9.9.9", "Shop",
		runtime.Version(),
		// Frames, with the panicking function first and its source.
		"http.failingHandler", "debug_page_test.go:",
		"the line the page highlights", `<span class="cur">`,
		`href="vscode://file/`,
		// Request.
		"posts.update", "GET|HEAD /posts/{post}", "Route parameter post", "user-42",
		"X-Request-Id", "req-1", "Hello", "page",
		`<td class="k">Authorization</td><td>[redacted]</td>`, `<td class="k">Cookie</td><td>[redacted]</td>`,
		`<td class="k">password</td><td>[redacted]</td>`, `<td class="k">card.secret</td><td>[redacted]</td>`,
		// Context.
		"select * from posts where id = ?", "[7]", "sqlite · 2ms", "GOMAXPROCS",
		"Copy as Markdown",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("debug page missing %q", want)
		}
	}
	for _, secret := range []string{"s3cr3t", "c00kie", "csrf-value", "k3y", "hunter2", "4242", "abc123"} {
		if strings.Contains(body, secret) {
			t.Errorf("debug page leaks %q", secret)
		}
	}
	if n := strings.Count(body, "[redacted]"); n < 6 {
		t.Errorf("[redacted] appears %d times", n)
	}
	if !strings.Contains(body, "api_token=redacted") {
		t.Error("URL query token not masked")
	}
	if strings.Contains(body, `mono">runtime/debug.Stack<`) || strings.Contains(body, `errors.NewPanicError</span>`) {
		t.Error("frames above the panic should be dropped")
	}
}

func TestDebugPageChainAndNoStack(t *testing.T) {
	inner := stderrors.New("connection refused")
	err := fmt.Errorf("saving post: %w", errors.Join(inner, stderrors.New("rollback failed")))
	body := renderDebug(t, err, RenderOptions{}, nil)
	for _, want := range []string{
		"*fmt.wrapError", "saving post: connection refused",
		"*errors.joinError", "connection refused", "rollback failed", "padding-left:16px",
		"Go errors carry no stack trace",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("debug page missing %q", want)
		}
	}
	stack, returned, _ := strings.Cut(body, `<section id="returned">`)
	if strings.Contains(stack, "<details") || strings.Contains(body, "href=\"vscode") {
		t.Error("no frames expected in the Stack section")
	}
	// Without the router's record, the renderer records where it received
	// the error.
	if !strings.Contains(returned, "Returned to the framework at") || !strings.Contains(returned, "reached the error renderer") ||
		!strings.Contains(returned, "http.renderDebug") || strings.Contains(returned, "http.RenderError<") {
		t.Error("the renderer's stack should start at RenderError's caller")
	}
	if strings.Contains(body, "Hello") {
		t.Error("an unparsed body must not be read")
	}
}

func TestDebugPageTracedErrorAndPostForm(t *testing.T) {
	body := renderDebug(t, fmt.Errorf("wrapped: %w", newTracedError()), RenderOptions{}, func(c *Ctx) {
		_ = c.R.ParseForm()
	})
	for _, want := range []string{"http.newTracedError", "http.TestDebugPageTracedErrorAndPostForm", "Hello"} {
		if !strings.Contains(body, want) {
			t.Errorf("debug page missing %q", want)
		}
	}
	// The test's own source is on the page (snippets), so check the row.
	if !strings.Contains(body, `<td class="k">password</td><td>[redacted]</td>`) {
		t.Error("password not masked")
	}
}

func TestDebugPageMissingSource(t *testing.T) {
	stack := "goroutine 1 [running]:\nexample.com/app.Show()\n\t/definitely/missing/show.go:12 +0x1\n"
	body := renderDebug(t, &errors.PanicError{Value: "x", Stack: []byte(stack)}, RenderOptions{}, nil)
	if !strings.Contains(body, "example.com/app.Show") || !strings.Contains(body, "/definitely/missing/show.go:12") {
		t.Error("frame missing")
	}
	if strings.Contains(body, "<pre>") || strings.Contains(body, "<a href") {
		t.Error("no snippet or link expected for a missing file without an editor")
	}
	if !strings.Contains(body, `<details class="frame app" open>`) {
		t.Error("application frame not expanded")
	}
}

func TestFlattenInput(t *testing.T) {
	var rows []debugpage.KV
	flattenInput(&rows, "", map[string]any{
		"user":   map[string]any{"name": "Ann", "password": "pw"},
		"tags":   []any{"a", nil},
		"secret": "s",
	})
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = r.Name + "=" + r.Value
	}
	want := "secret=[redacted] tags.0=a tags.1= user.name=Ann user.password=[redacted]"
	if got := strings.Join(parts, " "); got != want {
		t.Errorf("flattened = %q", got)
	}
}

func TestMaskedURL(t *testing.T) {
	u, _ := url.Parse("/a?b=1")
	if maskedURL(u) != "/a?b=1" {
		t.Error("plain URL changed")
	}
}

func TestDebugPageReturnedSection(t *testing.T) {
	// A panic's own stack says where it happened: no returned section.
	if body := renderDebug(t, recoveredPanic(), RenderOptions{}, nil); strings.Contains(body, `<section id="returned">`) {
		t.Error("a panic should not get a returned section")
	}
	// An error with its own stack gets no renderer's stack either.
	if body := renderDebug(t, errors.WithStack(stderrors.New("x")), RenderOptions{}, nil); strings.Contains(body, `<section id="returned">`) {
		t.Error("an error with a stack should not get the renderer's stack")
	}
	// A record for another error is ignored.
	body := renderDebug(t, stderrors.New("rendered"), RenderOptions{}, func(c *Ctx) {
		c.Set(returnedAtKey{}, &returnedAt{err: stderrors.New("other"), handler: 0})
	})
	if !strings.Contains(body, `<div class="note">`+renderedNote) {
		t.Error("a record of another error should be replaced by the renderer's stack")
	}
}

func TestErrorJSONWithStack(t *testing.T) {
	err := errors.WithStack(fmt.Errorf("wrapped: %w", stderrors.New("inner")))
	m := errorJSON(err, false, true)
	if m["exception"] != "*fmt.wrapError" || m["message"] != "wrapped: inner" {
		t.Errorf("payload = %v", m)
	}
	if trace := m["trace"].([]string); len(trace) == 0 || !strings.Contains(trace[0], "http.TestErrorJSONWithStack") {
		t.Errorf("trace = %v", m["trace"])
	}
	if m := errorJSON(err, false, false); m["message"] != "Server Error" || len(m) != 1 {
		t.Errorf("production payload = %v", m)
	}
}
