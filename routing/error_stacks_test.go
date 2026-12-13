package routing

import (
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

// failingRoute returns a plain error, with no stack of its own.
func failingRoute(*http.Ctx) error { return fmt.Errorf("order %d not saved", 7) }

// passThrough is a middleware that stays on the stack while the handler runs.
func passThrough(next http.Handler) http.Handler {
	return func(c *http.Ctx) error { return next(c) }
}

// debugRender is an error handler that renders the debug page.
func debugRender(c *http.Ctx, err error) {
	http.RenderError(c, nil, err, http.RenderOptions{Debug: true})
}

// The page shows the source around each frame, this file's included, so
// the checks look for markup (escaped in the source listing) rather than
// bare text.
func TestErrorStacks(t *testing.T) {
	tests := []struct {
		name   string
		on     bool
		want   []string
		absent []string
	}{
		{
			name: "on: the handler and its callers",
			on:   true,
			want: []string{
				"Returned to the framework at", "returned the error",
				"routing.failingRoute</span>", "routing.passThrough.func1</span>", "routing.(*Router).Handle</span>",
				`<div class="note">The route handler returned the error`,
			},
			absent: []string{`<div class="note">Captured when`, "routing.recordReturns"},
		},
		{
			name:   "off: only the renderer's stack",
			on:     false,
			want:   []string{"Returned to the framework at", `<div class="note">Captured when`, "routing.debugRender</span>"},
			absent: []string{"returned the error</span>", "routing.failingRoute</span>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New(WithErrorHandler(debugRender), WithErrorStacks(tt.on))
			r.Middleware(passThrough).Get("/orders", failingRoute)
			w := serve(t, r, "GET", "/orders")
			body := w.Body.String()
			if w.Code != 500 || !strings.Contains(body, "order 7 not saved") {
				t.Fatalf("status %d body %.200q", w.Code, body)
			}
			for _, s := range tt.want {
				if !strings.Contains(body, s) {
					t.Errorf("debug page missing %q", s)
				}
			}
			for _, s := range tt.absent {
				if strings.Contains(body, s) {
					t.Errorf("debug page shows %q", s)
				}
			}
		})
	}
}

func TestErrorStacksOffKeepsTheHandler(t *testing.T) {
	r := New()
	rt := r.Get("/", noop)
	if funcPC(r.routeHandler(rt)) != funcPC(noop) {
		t.Error("without error stacks the handler must run unwrapped")
	}
	r.SetErrorStacks(true)
	if funcPC(r.routeHandler(rt)) == funcPC(noop) {
		t.Error("with error stacks the handler is wrapped")
	}
	mustCompile(t, r)
	defer func() {
		if recover() == nil {
			t.Error("SetErrorStacks after Compile should panic")
		}
	}()
	r.SetErrorStacks(false)
}

func TestErrorStacksSkippedMiddleware(t *testing.T) {
	r := New(WithErrorHandler(debugRender), WithErrorStacks(true))
	r.EnableMiddlewareSkipping()
	r.Middleware(passThrough).Get("/orders", failingRoute)
	mustCompile(t, r)
	req := httptest.NewRequest("GET", "/orders", nil)
	req = req.WithContext(SkipMiddleware(req.Context()))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != stdhttp.StatusInternalServerError || !strings.Contains(w.Body.String(), "routing.failingRoute</span>") {
		t.Errorf("a chain without skipped middleware should record the handler too")
	}
}
