package errors

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
)

// Logger is what the Handler writes reports to. *slog.Logger implements it.
type Logger interface {
	LogAttrs(ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr)
}

// Handler decides whether and how errors are reported. It mirrors the
// reporting half of the source framework's exception handler.
//
// Configure a Handler at boot, then share it. Report is safe for concurrent
// use. Configuration methods are also safe, but calling them after boot is
// discouraged.
//
// The report pipeline for an error is:
//  1. Apply the first matching Map function.
//  2. Skip the error when it should not be reported: it was already
//     reported (with DontReportDuplicates), it implements ShouldntReport,
//     its type was passed to DontReport, a DontReportWhen callback matches,
//     the Throttle function rejects it, or a ThrottleUsing callback's
//     Lottery or rate limit drops it.
//  3. If the error implements SelfReporter and its Report method returns
//     true, stop.
//  4. Run the Report callbacks whose type matches. A callback that returns
//     false stops the pipeline.
//  5. Log the error at its Level, with Context attributes.
type Handler struct {
	// fake, when set, records reports instead of the pipeline (see Fake).
	fake atomic.Pointer[ReportFake]

	mu         sync.RWMutex
	logger     Logger
	mappers    []func(error) (error, bool)
	dontReport []func(error) bool
	callbacks  []func(context.Context, error) (handled, stop bool)
	levels     []func(error) (slog.Level, bool)
	contexts   []func(context.Context, error) []slog.Attr
	throttle   func(context.Context, error) bool
	throttles  []func(context.Context, error) Throttle
	limiter    func() (RateLimiter, error)
	localOnce  sync.Once
	local      *memoryLimiter

	keepThrottleKeys bool

	withoutDuplicates bool
	recent            recentSet

	// Rendering hooks. They take a context.Context so this package does
	// not depend on http; the http package's typed wrappers (http.Render,
	// http.ShouldRenderJSONWhen, http.Respond) pass the request's *http.Ctx.
	renderers      []RenderFunc
	renderJSONWhen func(ctx context.Context, err error) bool
	responder      func(ctx context.Context, err error, render func() error) error
	dontFlash      []string
}

// RenderFunc renders err for the request in ctx. It reports whether it
// handled the error; a non-nil error is rendered in its place.
type RenderFunc func(ctx context.Context, err error) (handled bool, rerr error)

// DefaultDontFlash returns the input keys never flashed back to the
// session after a validation error, as in the source framework. It is a
// new slice on every call.
func DefaultDontFlash() []string { return slices.Clone(defaultDontFlash) }

var defaultDontFlash = []string{"current_password", "password", "password_confirmation"}

// NewHandler returns a Handler that logs to logger. A nil logger discards
// reports until SetLogger is called.
func NewHandler(logger Logger) *Handler {
	return &Handler{logger: logger, dontFlash: DefaultDontFlash()}
}

// SetLogger replaces the logger reports are written to.
func (h *Handler) SetLogger(logger Logger) {
	h.mu.Lock()
	h.logger = logger
	h.mu.Unlock()
}

// Report registers a callback for errors of type T, the equivalent of the
// source framework's reportable(). The callback runs for every reported error
// whose tree contains a T. Return false from it to stop the default logging,
// as in the source; return true to continue.
func Report[T error](h *Handler, fn func(ctx context.Context, err T) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.callbacks = append(h.callbacks, func(ctx context.Context, err error) (bool, bool) {
		t, ok := AsType[T](err)
		if !ok {
			return false, false
		}
		return true, !fn(ctx, t)
	})
}

// DontReport stops errors of type T from being reported.
func DontReport[T error](h *Handler) {
	h.DontReportWhen(func(err error) bool {
		_, ok := AsType[T](err)
		return ok
	})
}

// DontReportWhen stops errors from being reported when fn returns true.
func (h *Handler) DontReportWhen(fn func(err error) bool) {
	h.mu.Lock()
	h.dontReport = append(h.dontReport, fn)
	h.mu.Unlock()
}

// Map converts errors of type From into another error before they are
// reported, the equivalent of the source framework's map().
func Map[From error](h *Handler, fn func(From) error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.mappers = append(h.mappers, func(err error) (error, bool) {
		f, ok := AsType[From](err)
		if !ok {
			return err, false
		}
		return fn(f), true
	})
}

// Level sets the log level used when an error of type T is reported. The
// default level is slog.LevelError.
func Level[T error](h *Handler, level slog.Level) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.levels = append(h.levels, func(err error) (slog.Level, bool) {
		_, ok := AsType[T](err)
		return level, ok
	})
}

// Context adds attributes to every report. fn runs for each reported error.
func (h *Handler) Context(fn func(ctx context.Context, err error) []slog.Attr) {
	h.mu.Lock()
	h.contexts = append(h.contexts, fn)
	h.mu.Unlock()
}

// Throttle sets a function that decides whether an error may be reported.
// Return false to drop the report. Use it for sampling, for example
// rand.Float64() < 0.01, or for rate limiting.
func (h *Handler) Throttle(fn func(ctx context.Context, err error) bool) {
	h.mu.Lock()
	h.throttle = fn
	h.mu.Unlock()
}

// DontReportDuplicates makes the handler report each error value at most
// once. The same value reported again, for example once by a job and again by
// the worker, is skipped.
func (h *Handler) DontReportDuplicates() {
	h.mu.Lock()
	h.withoutDuplicates = true
	h.mu.Unlock()
}

// ShouldReport reports whether err would be reported. It does not apply the
// throttle or record the error as reported.
func (h *Handler) ShouldReport(err error) bool {
	if err == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return !h.shouldntReportLocked(h.mapLocked(err))
}

// Report reports err through the pipeline described on Handler. A nil err is
// ignored.
func (h *Handler) Report(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if f := h.fake.Load(); f != nil && f.intercept(err) {
		return
	}
	h.mu.RLock()
	err = h.mapLocked(err)
	if h.shouldntReportLocked(err) {
		h.mu.RUnlock()
		return
	}
	throttle := h.throttle
	throttles, limiter, keepKeys := h.throttles, h.limiter, h.keepThrottleKeys
	callbacks := h.callbacks
	logger := h.logger
	withoutDuplicates := h.withoutDuplicates
	h.mu.RUnlock()

	if throttle != nil && !throttle(ctx, err) {
		return
	}
	if h.throttled(ctx, err, throttles, limiter, keepKeys) {
		return
	}
	if withoutDuplicates && !h.recent.add(err) {
		return
	}

	if sr, ok := AsType[SelfReporter](err); ok && sr.Report(ctx) {
		return
	}
	for _, cb := range callbacks {
		if handled, stop := cb(ctx, err); handled && stop {
			return
		}
	}

	if logger == nil {
		return
	}
	logger.LogAttrs(ctx, h.level(err), err.Error(), h.attrs(ctx, err)...)
}

func (h *Handler) mapLocked(err error) error {
	for _, m := range h.mappers {
		if mapped, ok := m(err); ok && mapped != nil {
			return mapped
		}
	}
	return err
}

func (h *Handler) shouldntReportLocked(err error) bool {
	if h.withoutDuplicates && h.recent.has(err) {
		return true
	}
	if _, ok := AsType[ShouldntReport](err); ok {
		return true
	}
	for _, fn := range h.dontReport {
		if fn(err) {
			return true
		}
	}
	return false
}

func (h *Handler) level(err error) slog.Level {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, fn := range h.levels {
		if l, ok := fn(err); ok {
			return l
		}
	}
	return slog.LevelError
}

func (h *Handler) attrs(ctx context.Context, err error) []slog.Attr {
	attrs := []slog.Attr{slog.String("error_type", typeName(err))}
	if pe, ok := AsType[*PanicError](err); ok {
		attrs = append(attrs, slog.String("stack", string(pe.Stack)))
	}
	if he, ok := AsType[*HTTPError](err); ok {
		attrs = append(attrs, slog.Int("status", he.Status))
	}
	if cp, ok := AsType[ContextProvider](err); ok {
		attrs = append(attrs, cp.ReportContext()...)
	}
	h.mu.RLock()
	contexts := h.contexts
	h.mu.RUnlock()
	for _, fn := range contexts {
		attrs = append(attrs, fn(ctx, err)...)
	}
	return attrs
}

// recentSet remembers recently reported error values, for DontReportDuplicates.
// It is a bounded ring: the source tracks reported exceptions per request, and
// a long-lived Go process must not grow without limit.
type recentSet struct {
	mu   sync.Mutex
	ring [recentSize]error
	next int
}

const recentSize = 256

// add records err and reports whether it was new.
func (s *recentSet) add(err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, seen := range s.ring {
		if seen != nil && sameValue(seen, err) {
			return false
		}
	}
	s.ring[s.next] = err
	s.next = (s.next + 1) % recentSize
	return true
}

func (s *recentSet) has(err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, seen := range s.ring {
		if seen != nil && sameValue(seen, err) {
			return true
		}
	}
	return false
}

// sameValue reports whether a and b are the same error value. Comparing two
// interfaces panics when their dynamic type is not comparable; such errors
// are never treated as duplicates.
func sameValue(a, b error) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b //nolint:errorlint // identity of the value is the point, not error matching
}

// typeName returns the type of err for reports, ignoring the *StackError
// annotations WithStack adds.
func typeName(err error) string {
	return fmt.Sprintf("%T", withoutStack(err))
}

// MapError applies the Map callbacks to err, as Report and rendering do.
func (h *Handler) MapError(err error) error {
	if err == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.mapLocked(err)
}

// AddRenderer registers a low-level render callback. Most code uses the
// typed http.Render[T] instead.
func (h *Handler) AddRenderer(fn RenderFunc) {
	h.mu.Lock()
	h.renderers = append(h.renderers, fn)
	h.mu.Unlock()
}

// Renderers returns the render callbacks in registration order.
func (h *Handler) Renderers() []RenderFunc {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.renderers
}

// SetRenderJSONWhen sets the callback deciding whether an error is rendered
// as JSON, the source framework's shouldRenderJsonWhen. Most code uses
// http.ShouldRenderJSONWhen.
func (h *Handler) SetRenderJSONWhen(fn func(ctx context.Context, err error) bool) {
	h.mu.Lock()
	h.renderJSONWhen = fn
	h.mu.Unlock()
}

// RenderJSONWhen returns the callback set with SetRenderJSONWhen, or nil.
func (h *Handler) RenderJSONWhen() func(ctx context.Context, err error) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.renderJSONWhen
}

// SetResponder sets the callback that wraps the rendering of every error,
// the source framework's respond(). Most code uses http.Respond.
func (h *Handler) SetResponder(fn func(ctx context.Context, err error, render func() error) error) {
	h.mu.Lock()
	h.responder = fn
	h.mu.Unlock()
}

// Responder returns the callback set with SetResponder, or nil.
func (h *Handler) Responder() func(ctx context.Context, err error, render func() error) error {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.responder
}

// DontFlash adds input keys that are never flashed to the session when a
// validation error redirects back.
func (h *Handler) DontFlash(keys ...string) {
	h.mu.Lock()
	for _, k := range keys {
		if !slices.Contains(h.dontFlash, k) {
			h.dontFlash = append(h.dontFlash, k)
		}
	}
	h.mu.Unlock()
}

// DontFlashKeys returns the keys registered with DontFlash, including
// DefaultDontFlash.
func (h *Handler) DontFlashKeys() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return slices.Clone(h.dontFlash)
}
