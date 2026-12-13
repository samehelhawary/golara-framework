package http

import (
	"context"
	stdhttp "net/http"
	"sync"
	"time"
)

// Handler handles a request. Returning a non-nil error hands it to the
// application's error handler, which reports and renders it.
type Handler func(c *Ctx) error

// Middleware wraps a Handler. Call next to continue the chain.
type Middleware func(next Handler) Handler

// Param is one matched route parameter.
type Param struct {
	Key   string
	Value string
}

// RouteInfo is the view of the matched route that a Ctx exposes. The routing
// package implements it; http does not import routing.
type RouteInfo interface {
	// Name returns the route name, or "" for an unnamed route.
	Name() string
	// URI returns the route template, for example "/posts/{post}".
	URI() string
	// Methods returns the HTTP methods the route answers to.
	Methods() []string
}

// maxInlineParams is how many route parameters a Ctx stores without
// allocating. Routes with more parameters still work; the extra ones spill
// into a heap slice.
const maxInlineParams = 8

// Ctx is the per-request context: the request, the response writer, the
// matched route and its parameters, and lazily parsed input.
//
// A Ctx comes from a pool and is only valid during the request. Do not keep
// it after the handler returns: copy what you need, and use
// context.WithoutCancel(c) for work that outlives the request (for example
// with foundation's Defer).
//
// Ctx implements context.Context by delegating to the request's context, so
// it can be passed anywhere a ctx is expected.
type Ctx struct {
	// W is the response writer. It records the status and the bytes written.
	// Response returns it too.
	W *ResponseWriter
	// R is the underlying request. Request returns it too.
	R *stdhttp.Request

	params    [maxInlineParams]Param
	nparams   int
	extra     []Param // parameters beyond maxInlineParams
	route     RouteInfo
	after     []func(c *Ctx) // AfterResponse hooks
	session   Session
	cookieEnc func(ck *stdhttp.Cookie)

	rw     ResponseWriter // backing storage for W, to avoid a separate allocation
	values map[any]any    // request-scoped values set with Set; nil until first use
	state  ctxState       // lazily parsed input and other per-request caches; see input.go
}

var ctxPool = sync.Pool{New: func() any { return new(Ctx) }}

// Request returns the underlying request, the same value as the R field.
func (c *Ctx) Request() *stdhttp.Request { return c.R }

// Response returns the response writer, the same value as the W field. It
// records the status and the bytes written.
func (c *Ctx) Response() *ResponseWriter { return c.W }

// acquireCtx returns a pooled Ctx bound to w and r. The router and the
// kernel call it; application code normally receives a Ctx from them.
// Every acquireCtx must be paired with releaseCtx.
func acquireCtx(w stdhttp.ResponseWriter, r *stdhttp.Request) *Ctx {
	c := ctxPool.Get().(*Ctx)
	c.rw.reset(w)
	c.W = &c.rw
	c.R = r
	return c
}

// releaseCtx resets c and returns it to the pool. c must not be used
// afterwards.
func releaseCtx(c *Ctx) {
	c.W = nil
	c.R = nil
	for i := 0; i < c.nparams; i++ {
		c.params[i] = Param{}
	}
	c.nparams = 0
	c.extra = c.extra[:0]
	c.route = nil
	c.session = nil
	c.cookieEnc = nil
	clear(c.after)
	c.after = c.after[:0]
	clear(c.values)
	c.state.reset()
	c.rw.reset(nil)
	ctxPool.Put(c)
}

// addParam appends a matched route parameter. It is used by the router.
func (c *Ctx) addParam(key, value string) {
	if c.nparams < maxInlineParams {
		c.params[c.nparams] = Param{Key: key, Value: value}
		c.nparams++
		return
	}
	c.extra = append(c.extra, Param{Key: key, Value: value})
}

// resetParams removes all route parameters. It is used by the router when a
// match attempt is abandoned.
func (c *Ctx) resetParams() {
	for i := 0; i < c.nparams; i++ {
		c.params[i] = Param{}
	}
	c.nparams = 0
	c.extra = c.extra[:0]
}

// setRoute records the matched route. It is used by the router.
func (c *Ctx) setRoute(r RouteInfo) { c.route = r }

// Route returns the matched route, or nil when no route matched (for
// example inside global middleware that runs before routing).
func (c *Ctx) Route() RouteInfo { return c.route }

// Param returns the value of the route parameter name, or "" when absent.
func (c *Ctx) Param(name string) string {
	v, _ := c.LookupParam(name)
	return v
}

// LookupParam returns the value of the route parameter name and whether it
// is present.
func (c *Ctx) LookupParam(name string) (string, bool) {
	for i := 0; i < c.nparams; i++ {
		if c.params[i].Key == name {
			return c.params[i].Value, true
		}
	}
	for _, p := range c.extra {
		if p.Key == name {
			return p.Value, true
		}
	}
	return "", false
}

// SetParam replaces the value of an existing route parameter, or adds it.
// Middleware such as model binding uses it.
func (c *Ctx) SetParam(name, value string) {
	for i := 0; i < c.nparams; i++ {
		if c.params[i].Key == name {
			c.params[i].Value = value
			return
		}
	}
	for i := range c.extra {
		if c.extra[i].Key == name {
			c.extra[i].Value = value
			return
		}
	}
	c.addParam(name, value)
}

// Params returns a copy of all route parameters in match order.
func (c *Ctx) Params() []Param {
	out := make([]Param, 0, c.nparams+len(c.extra))
	out = append(out, c.params[:c.nparams]...)
	return append(out, c.extra...)
}

// Set stores a request-scoped value, for example the authenticated user or a
// resolved model. Keys follow the context.WithValue conventions: use an
// unexported key type.
func (c *Ctx) Set(key, value any) {
	if c.values == nil {
		c.values = make(map[any]any, 4)
	}
	c.values[key] = value
}

// Get returns a value stored with Set.
func (c *Ctx) Get(key any) (any, bool) {
	v, ok := c.values[key]
	return v, ok
}

// Deadline implements context.Context.
func (c *Ctx) Deadline() (time.Time, bool) { return c.reqContext().Deadline() }

// Done implements context.Context.
func (c *Ctx) Done() <-chan struct{} { return c.reqContext().Done() }

// Err implements context.Context.
func (c *Ctx) Err() error { return c.reqContext().Err() }

// Value implements context.Context. Values stored with Set take precedence
// over the request context's values.
func (c *Ctx) Value(key any) any {
	if v, ok := c.values[key]; ok {
		return v
	}
	if _, ok := key.(ctxSelfKey); ok {
		return c
	}
	return c.reqContext().Value(key)
}

type ctxSelfKey struct{}

// FromContext returns the Ctx that ctx is or derives from, or nil. It finds
// the Ctx when a handler passed it (or a context made from it) as the
// context; a context made from Ctx.Context does not lead back to it.
//
// Like the Ctx itself, the result is only valid until the request ends.
func FromContext(ctx context.Context) *Ctx {
	if c, ok := ctx.(*Ctx); ok {
		return c
	}
	c, _ := ctx.Value(ctxSelfKey{}).(*Ctx)
	return c
}

// Context returns the request's context.Context. Prefer passing c itself;
// this is for APIs that need the exact request context.
func (c *Ctx) Context() context.Context { return c.reqContext() }

// releasedContext is the context of a released Ctx: canceled. Goroutines
// that outlive the request may still hold the Ctx as their context (the
// database/sql goroutine watching a query's rows, for one); they see a
// canceled context instead of a nil request.
var releasedContext = func() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}()

// reqContext is the request's context, or releasedContext once the Ctx
// was released.
func (c *Ctx) reqContext() context.Context {
	if r := c.R; r != nil {
		return r.Context()
	}
	return releasedContext
}

var _ context.Context = (*Ctx)(nil)

// AfterResponse registers fn to run after the response has been sent: the
// equivalent of the source framework's terminable middleware and of work
// done after fastcgi_finish_request. The hooks run in registration order,
// still on the request goroutine, before the Ctx is released.
func (c *Ctx) AfterResponse(fn func(c *Ctx)) { c.after = append(c.after, fn) }

// finish completes the response: if the handler wrote nothing, it sends an
// empty 200 through the ResponseWriter (so BeforeWriteHeader hooks run),
// then it runs the AfterResponse hooks. The kernel and the router call it
// once the handler chain has finished.
func finish(c *Ctx) {
	if !c.W.Written() {
		c.W.WriteHeader(stdhttp.StatusOK)
	}
	runAfterResponse(c)
}

// runAfterResponse flushes the response to the client and then runs the
// AfterResponse hooks. The kernel and the router call it once the handler
// chain has finished; application code does not need to.
func runAfterResponse(c *Ctx) {
	if len(c.after) == 0 {
		return
	}
	if c.W.Written() {
		c.W.Flush()
	}
	for i := 0; i < len(c.after); i++ { // hooks may register more hooks
		c.after[i](c)
	}
	// Each hook runs once, even if finish is called again.
	clear(c.after)
	c.after = c.after[:0]
}
