package client

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	stdhttp "net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Factory creates requests and holds what they share: the transport,
// global options and middleware, event callbacks and fakes. It is the
// source framework's HTTP client Factory and is safe for concurrent use.
type Factory struct {
	base stdhttp.RoundTripper

	transports sync.Map // transportKey -> stdhttp.RoundTripper

	mu         sync.RWMutex
	globalOpts []func(*PendingRequest)
	middleware []Middleware
	onSending  []func(*Request)
	onReceived []func(*Request, *Response)
	onFailed   []func(*Request, *ConnectionError)

	fake fakeState
}

type transportKey struct {
	insecure bool
	connect  time.Duration
}

// FactoryOption configures NewFactory.
type FactoryOption func(f *Factory)

// WithBaseTransport sends every request through rt. TLS verification and
// connect timeouts cannot be changed per request then, because rt is not
// an *http.Transport the factory can clone.
func WithBaseTransport(rt stdhttp.RoundTripper) FactoryOption {
	return func(f *Factory) { f.base = rt }
}

// NewFactory returns a factory. By default it uses one shared
// http.Transport with connection reuse.
func NewFactory(opts ...FactoryOption) *Factory {
	f := &Factory{}
	for _, o := range opts {
		o(f)
	}
	return f
}

// New returns a PendingRequest with the global options applied.
func (f *Factory) New() *PendingRequest {
	p := newPendingRequest(f)
	f.mu.RLock()
	opts := slices.Clone(f.globalOpts)
	p.middleware = slices.Clone(f.middleware)
	f.mu.RUnlock()
	for _, o := range opts {
		o(p)
	}
	return p
}

// GlobalOptions applies fn to every new PendingRequest (base URL, timeouts,
// headers, ...).
func (f *Factory) GlobalOptions(fn func(p *PendingRequest)) *Factory {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.globalOpts = append(f.globalOpts, fn)
	return f
}

// GlobalMiddleware adds transport middleware to every request. It runs
// before the request's own middleware.
func (f *Factory) GlobalMiddleware(mw ...Middleware) *Factory {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.middleware = append(f.middleware, mw...)
	return f
}

// GlobalRequestMiddleware adds request middleware to every request.
func (f *Factory) GlobalRequestMiddleware(fn func(r *stdhttp.Request) *stdhttp.Request) *Factory {
	return f.GlobalMiddleware(requestMiddleware(fn))
}

// GlobalResponseMiddleware adds response middleware to every request.
func (f *Factory) GlobalResponseMiddleware(fn func(r *stdhttp.Response) *stdhttp.Response) *Factory {
	return f.GlobalMiddleware(responseMiddleware(fn))
}

// OnRequestSending registers a callback run before each request is sent,
// the source framework's RequestSending event. The event dispatcher
// arrives in a later phase.
func (f *Factory) OnRequestSending(fn func(r *Request)) *Factory {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onSending = append(f.onSending, fn)
	return f
}

// OnResponseReceived registers a callback run for each response (each
// retry attempt included), the source framework's ResponseReceived event.
func (f *Factory) OnResponseReceived(fn func(r *Request, resp *Response)) *Factory {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onReceived = append(f.onReceived, fn)
	return f
}

// OnConnectionFailed registers a callback run when no response was
// received, the source framework's ConnectionFailed event.
func (f *Factory) OnConnectionFailed(fn func(r *Request, err *ConnectionError)) *Factory {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onFailed = append(f.onFailed, fn)
	return f
}

func (f *Factory) responseReceived(r *Request, resp *Response) {
	f.mu.RLock()
	fns := f.onReceived
	f.mu.RUnlock()
	for _, fn := range fns {
		fn(r, resp)
	}
}

func (f *Factory) connectionFailed(r *Request, err *ConnectionError) {
	f.mu.RLock()
	fns := f.onFailed
	f.mu.RUnlock()
	for _, fn := range fns {
		fn(r, err)
	}
}

// transport returns the shared transport for the TLS and connect-timeout
// settings, creating it once.
func (f *Factory) transport(insecure bool, connect time.Duration) stdhttp.RoundTripper {
	if f.base != nil {
		return f.base
	}
	key := transportKey{insecure, connect}
	if t, ok := f.transports.Load(key); ok {
		return t.(stdhttp.RoundTripper)
	}
	t := stdhttp.DefaultTransport.(*stdhttp.Transport).Clone()
	dialer := &net.Dialer{Timeout: connect, KeepAlive: 30 * time.Second}
	t.DialContext = dialer.DialContext
	t.MaxIdleConnsPerHost = 64
	if insecure {
		if t.TLSClientConfig == nil {
			t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		t.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // requested with WithoutVerifying
	}
	actual, _ := f.transports.LoadOrStore(key, t)
	return actual.(stdhttp.RoundTripper)
}

var errTooManyRedirects = errors.New("client: too many redirects")

// httpClient builds the client for p: middleware, before-sending
// callbacks, recording, digest auth and fakes around the transport.
func (f *Factory) httpClient(p *PendingRequest) *stdhttp.Client {
	rt := p.transport
	if rt == nil {
		rt = f.transport(p.insecure, p.connTimeout)
	}
	if len(p.stubs) > 0 || f.fake.active() {
		rt = &fakeTransport{f: f, stubs: p.stubs, next: rt}
	}
	if p.digest {
		rt = &digestTransport{user: p.user, pass: p.pass, next: rt}
	}
	if f.fake.isRecording() {
		rt = &recorder{f: f, next: rt}
	}
	f.mu.RLock()
	sending := f.onSending
	f.mu.RUnlock()
	if len(p.before) > 0 || len(sending) > 0 {
		rt = &beforeSending{fns: append(slices.Clone(p.before), sending...), next: rt}
	}
	for i := len(p.middleware) - 1; i >= 0; i-- {
		rt = p.middleware[i](rt)
	}
	maxRedirects := p.maxRedirects
	noRedirects := p.noRedirects
	return &stdhttp.Client{
		Transport: rt,
		CheckRedirect: func(_ *stdhttp.Request, via []*stdhttp.Request) error {
			if noRedirects {
				return stdhttp.ErrUseLastResponse
			}
			if len(via) > maxRedirects {
				return fmt.Errorf("%w: will not follow more than %d redirects", errTooManyRedirects, maxRedirects)
			}
			return nil
		},
	}
}

type beforeSending struct {
	fns  []func(*Request)
	next stdhttp.RoundTripper
}

func (b *beforeSending) RoundTrip(r *stdhttp.Request) (*stdhttp.Response, error) {
	view := newRequest(r)
	for _, fn := range b.fns {
		fn(view)
	}
	return b.next.RoundTrip(view.raw)
}

// Pool sends the requests fn queues concurrently and waits for them.
func (f *Factory) Pool(ctx context.Context, fn func(p *Pool), opts ...PoolOption) *PoolResults {
	p := &Pool{f: f}
	fn(p)
	return p.run(ctx, opts...)
}

// The default factory behind the package functions.
var defaultFactory atomic.Pointer[Factory]

func init() { defaultFactory.Store(NewFactory()) }

// Default returns the package's default factory.
func Default() *Factory { return defaultFactory.Load() }

// SetDefault replaces the default factory and returns the previous one.
func SetDefault(f *Factory) *Factory { return defaultFactory.Swap(f) }

// New returns a PendingRequest from the default factory.
func New() *PendingRequest { return Default().New() }

// Get sends a GET request with the default factory.
func Get(ctx context.Context, url string, query ...Query) (*Response, error) {
	return New().Get(ctx, url, query...)
}

// Post sends a POST request with the default factory.
func Post(ctx context.Context, url string, data ...any) (*Response, error) {
	return New().Post(ctx, url, data...)
}

// Put sends a PUT request with the default factory.
func Put(ctx context.Context, url string, data ...any) (*Response, error) {
	return New().Put(ctx, url, data...)
}

// Patch sends a PATCH request with the default factory.
func Patch(ctx context.Context, url string, data ...any) (*Response, error) {
	return New().Patch(ctx, url, data...)
}

// Delete sends a DELETE request with the default factory.
func Delete(ctx context.Context, url string, data ...any) (*Response, error) {
	return New().Delete(ctx, url, data...)
}

// Head sends a HEAD request with the default factory.
func Head(ctx context.Context, url string, query ...Query) (*Response, error) {
	return New().Head(ctx, url, query...)
}

// RunPool runs a pool with the default factory.
func RunPool(ctx context.Context, fn func(p *Pool), opts ...PoolOption) *PoolResults {
	return Default().Pool(ctx, fn, opts...)
}
