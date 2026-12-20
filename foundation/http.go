package foundation

import (
	"context"
	stderrors "errors"
	"fmt"
	stdlog "log"
	"log/slog"
	"maps"
	"net"
	stdhttp "net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// httpKit is package http's request plumbing (internal/httpkit).
var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// WithRouting registers routes and middleware. The hooks run after the
// providers have booted, in the order given, and the router is compiled
// right after them, so a route error fails Create. It is the equivalent of
// the source framework's withRouting and withMiddleware.
//
//	foundation.Configure(foundation.UseBasePath(dir)).
//		WithRouting(func(r *routing.Router) {
//			r.Get("/", home).As("home")
//		})
func (b *Builder) WithRouting(fns ...func(r *routing.Router)) *Builder {
	b.routing = append(b.routing, fns...)
	return b
}

// Router returns the application router. Providers may add routes to it in
// their Boot method; it is compiled when the app finishes booting.
func (a *App) Router() *routing.Router { return a.router }

// Handler returns the application as a net/http Handler: the HTTP kernel,
// wrapped in the WrapHandler middleware. The kernel recovers panics,
// reports them and renders a 500 response.
func (a *App) Handler() stdhttp.Handler {
	a.wrapMu.Lock()
	defer a.wrapMu.Unlock()
	if len(a.wrappers) == 0 {
		return (*kernel)(a)
	}
	if a.wrapped == nil {
		var h stdhttp.Handler = (*kernel)(a)
		for i := len(a.wrappers) - 1; i >= 0; i-- {
			h = a.wrappers[i](h)
		}
		a.wrapped = h
	}
	return a.wrapped
}

// WrapHandler wraps the HTTP kernel in net/http middleware, outside the
// router and its global middleware: it sees every request, with the
// response the kernel wrote for errors and panics too, as a tracing or
// metrics middleware needs. The first one added is the outermost. Call it
// from a provider, before the application serves.
func (a *App) WrapHandler(mw func(stdhttp.Handler) stdhttp.Handler) {
	a.wrapMu.Lock()
	defer a.wrapMu.Unlock()
	a.wrappers = append(a.wrappers, mw)
	a.wrapped = nil
}

// kernel is the HTTP kernel. It is the App under another method set, so
// Handler allocates nothing.
type kernel App

func (k *kernel) ServeHTTP(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	a := (*App)(k)
	ctx := r.Context()
	if a.stickyDB {
		// Reads after a write in this request go to the write pool.
		ctx = database.WithStickyScope(ctx)
	}
	if a.clock != nil && !chrono.HasClock(ctx) {
		// chrono.Now(c) in a handler reads the application clock, in
		// config app.timezone, unless an outer handler set a clock.
		ctx = chrono.WithClock(ctx, a.clock)
	}
	if ctx != r.Context() {
		r = r.WithContext(ctx)
	}
	c := httpKit.Acquire(w, r)
	defer func() {
		if v := recover(); v != nil {
			if v == stdhttp.ErrAbortHandler { //nolint:errorlint // sentinel compared by identity, as net/http does
				httpKit.Release(c)
				panic(v)
			}
			a.renderError(c, errors.NewPanicError(v))
		}
		httpKit.Release(c)
	}()
	a.router.Handle(c)
	httpKit.Finish(c)
}

// renderError reports err and, when nothing was written yet, renders it
// with http.RenderError (JSON or an HTML error page; details when app.debug).
// Errors that carry an HTTP status (*errors.HTTPError) are not reported, as
// in the source framework.
func (a *App) renderError(c *http.Ctx, err error) {
	errors.RunRenderHook(c, err)
	a.handler.Report(c, err)
	if c.W.Written() {
		return
	}
	opts := http.RenderOptions{Debug: a.debug, View: a.errorView}
	if a.debug {
		a.debugPageOptions(&opts)
	}
	http.RenderError(c, a.handler, err, opts)
}

// maxDebugQueries caps the logged queries the debug page lists per
// connection.
const maxDebugQueries = 100

// debugPageOptions fills in what the debug page shows besides the error and
// the request: the application, the app.editor setting, the authenticated
// user when the request already loaded one, and the query log of the
// connections that have it enabled.
func (a *App) debugPageOptions(o *http.RenderOptions) {
	o.AppName = config.Get[string](a.config, "app.name")
	o.Environment = a.envName
	o.Version = FrameworkVersion()
	o.Editor = config.Get[string](a.config, "app.editor")
	if m := a.Auth(); m != nil {
		o.User = func(c *http.Ctx) string {
			if !m.HasResolvedGuards(c) {
				return ""
			}
			g, err := m.Guard(c)
			if err != nil || !g.HasUser() {
				return ""
			}
			u, err := g.User()
			if err != nil || u == nil {
				return ""
			}
			return fmt.Sprint(u.AuthIdentifier())
		}
	}
	if a.db != nil {
		o.Queries = func(*http.Ctx) []http.DebugQuery {
			conns := a.db.Connections()
			names := slices.Sorted(maps.Keys(conns))
			var out []http.DebugQuery
			for _, name := range names {
				conn := conns[name]
				if !conn.LoggingQueries() {
					continue
				}
				log := conn.QueryLog()
				if len(log) > maxDebugQueries {
					log = log[len(log)-maxDebugQueries:]
				}
				// redact_bindings keeps bound values (tokens, session ids) out
				// of the page, as it keeps them out of query error messages.
				redact, _ := strconv.ParseBool(fmt.Sprint(conn.Config().Options["redact_bindings"]))
				for _, q := range log {
					dq := http.DebugQuery{Connection: name, SQL: q.SQL, Bindings: q.Bindings, Time: q.Time}
					if redact {
						dq.Bindings = nil
					}
					out = append(out, dq)
				}
			}
			return out
		}
	}
}

// ServeOptions configures App.Serve.
type ServeOptions struct {
	// Addr is the listen address. The default is ":8000", like the source
	// framework's serve command.
	Addr string
	// ShutdownTimeout bounds the graceful shutdown. The default is the
	// application's, set with Builder.WithShutdownTimeout (10 seconds).
	ShutdownTimeout time.Duration
	// Server, when set, is used as the base server; its Handler and Addr
	// are overwritten.
	Server *stdhttp.Server
	// Listener, when set, is served instead of listening on Addr.
	Listener net.Listener
	// Signals stop the server gracefully. The default is os.Interrupt and
	// SIGTERM.
	Signals []os.Signal
}

// Serve runs the HTTP server until ctx is done or a stop signal arrives,
// then shuts down gracefully: in-flight requests finish (bounded by
// ShutdownTimeout), then the app's Shutdown runs terminating callbacks,
// waits for deferred work and closes the logger.
func (a *App) Serve(ctx context.Context, opts ServeOptions) error {
	if opts.Addr == "" {
		opts.Addr = ":8000"
	}
	if opts.ShutdownTimeout <= 0 {
		opts.ShutdownTimeout = a.shutdownTimeout
	}
	if opts.ShutdownTimeout <= 0 {
		opts.ShutdownTimeout = defaultShutdownTimeout
	}
	if len(opts.Signals) == 0 {
		opts.Signals = []os.Signal{os.Interrupt, syscall.SIGTERM}
	}
	srv := opts.Server
	if srv == nil {
		srv = &stdhttp.Server{
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
	}
	srv.Addr = opts.Addr
	srv.Handler = a.Handler()
	if srv.ErrorLog == nil {
		srv.ErrorLog = slogErrorLog(a)
	}

	ctx, stop := signal.NotifyContext(ctx, opts.Signals...)
	defer stop()

	errc := make(chan error, 1)
	go func() {
		var err error
		if opts.Listener != nil {
			err = srv.Serve(opts.Listener)
		} else {
			err = srv.ListenAndServe()
		}
		errc <- err
	}()

	var serveErr error
	select {
	case err := <-errc:
		if !stderrors.Is(err, stdhttp.ErrServerClosed) {
			serveErr = fmt.Errorf("foundation: serve: %w", err)
		}
	case <-ctx.Done():
	}

	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opts.ShutdownTimeout)
	defer cancel()
	return stderrors.Join(serveErr, srv.Shutdown(sctx), a.Shutdown(sctx))
}

func slogErrorLog(a *App) *stdlog.Logger {
	return slog.NewLogLogger(a.logger.Handler(), slog.LevelError)
}
