package log

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/ctxdata"
)

// sharedContext holds the manager's shared attributes. It is replaced, never
// modified, so handlers read it without a lock.
type sharedContext struct {
	attrs atomic.Pointer[[]slog.Attr]
	funcs atomic.Pointer[[]func(context.Context) []slog.Attr]
}

func (s *sharedContext) load() []slog.Attr {
	if p := s.attrs.Load(); p != nil {
		return *p
	}
	return nil
}

// ctxHandler adds the shared context and the ctxdata values to every record
// before passing it on.
type ctxHandler struct {
	inner  slog.Handler
	shared *sharedContext
}

func (h *ctxHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.inner.Enabled(ctx, l)
}

func (h *ctxHandler) Handle(ctx context.Context, r slog.Record) error {
	var event *slog.Record
	if wantsLogged(ctx) {
		c := r.Clone()
		event = &c
	}
	shared := h.shared.load()
	if len(shared) > 0 {
		r.AddAttrs(shared...)
	}
	if ctx != nil && ctxdata.Len(ctx) > 0 {
		ctxdata.Each(ctx, func(k string, v any) { r.AddAttrs(slog.Any(k, v)) })
	}
	if fns := h.shared.funcs.Load(); fns != nil && ctx != nil {
		for _, fn := range *fns {
			r.AddAttrs(fn(ctx)...)
		}
	}
	err := h.inner.Handle(ctx, r)
	if event != nil {
		if evErr := dispatchLogged(ctx, *event, shared); evErr != nil {
			return errors.Join(err, evErr)
		}
	}
	return err
}

func (h *ctxHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ctxHandler{inner: h.inner.WithAttrs(attrs), shared: h.shared}
}

func (h *ctxHandler) WithGroup(name string) slog.Handler {
	return &ctxHandler{inner: h.inner.WithGroup(name), shared: h.shared}
}

// fanout sends each record to every child handler that is enabled for its
// level, the equivalent of the stack driver.
type fanout struct {
	handlers         []slog.Handler
	ignoreExceptions bool
}

func (f *fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range f.handlers {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (f *fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f.handlers {
		if !h.Enabled(ctx, r.Level) {
			continue
		}
		if err := h.Handle(ctx, r.Clone()); err != nil && !f.ignoreExceptions {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (f *fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	return f.with(func(h slog.Handler) slog.Handler { return h.WithAttrs(attrs) })
}

func (f *fanout) WithGroup(name string) slog.Handler {
	return f.with(func(h slog.Handler) slog.Handler { return h.WithGroup(name) })
}

func (f *fanout) with(fn func(slog.Handler) slog.Handler) slog.Handler {
	hs := slices.Clone(f.handlers)
	for i := range hs {
		hs[i] = fn(hs[i])
	}
	return &fanout{handlers: hs, ignoreExceptions: f.ignoreExceptions}
}
