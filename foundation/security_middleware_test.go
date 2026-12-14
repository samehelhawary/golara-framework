package foundation

import (
	"context"
	"errors"
	"log/slog"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"

	golaraerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
)

// contextLogger records the request ID of each logged error's context.
type contextLogger struct{ ids []string }

func (l *contextLogger) LogAttrs(ctx context.Context, _ slog.Level, _ string, _ ...slog.Attr) {
	l.ids = append(l.ids, middleware.RequestIDFrom(ctx))
}

func secureApp(t testing.TB, logger *contextLogger) *App {
	return mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithMiddleware(func(m *Middleware) {
			m.Prepend(middleware.RequestID(middleware.RequestIDOptions{}))
			m.Append(middleware.SecurityHeaders(middleware.DefaultSecurityHeaders()))
		}).
		WithRouting(func(r *routing.Router) {
			r.Get("/", func(c *http.Ctx) error { return c.String(200, "Hello, World!") })
			r.Get("/boom", func(*http.Ctx) error { return errors.New("database down") })
		}).
		WithExceptions(func(h *golaraerrors.Handler) {
			if logger != nil {
				h.SetLogger(logger)
			}
		}))
}

// TestSecurityMiddlewareThroughKernel checks both middleware in the global
// stack: an error response keeps the headers, and the error is logged with
// the request's ID.
func TestSecurityMiddlewareThroughKernel(t *testing.T) {
	logger := &contextLogger{}
	app := secureApp(t, logger)
	for _, target := range []string{"/", "/boom", "/missing"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", target, nil)
		req.Header.Set("X-Request-Id", "req-"+target[1:])
		app.Handler().ServeHTTP(w, req)
		if got := w.Header().Get("X-Request-Id"); got != "req-"+target[1:] {
			t.Errorf("%s: X-Request-Id = %q", target, got)
		}
		if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s (%d): X-Content-Type-Options = %q", target, w.Code, got)
		}
	}
	if len(logger.ids) != 1 || logger.ids[0] != "req-boom" {
		t.Errorf("logged request IDs = %q, want the failed request's", logger.ids)
	}
}

func BenchmarkHelloWorldKernelSecure(b *testing.B) {
	b.ReportAllocs()
	h := secureApp(b, nil).Handler()
	req := httptest.NewRequest("GET", "/", nil)
	w := &discardWriter{h: stdhttp.Header{}}
	for b.Loop() {
		clear(w.h)
		h.ServeHTTP(w, req)
	}
}
