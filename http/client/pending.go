package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	stdhttp "net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/arr"
)

// Defaults of the source framework's HTTP client.
const (
	DefaultTimeout        = 30 * time.Second
	DefaultConnectTimeout = 10 * time.Second
	DefaultMaxRedirects   = 5
)

// Query holds query parameters. Nested maps and lists use bracket notation
// (a[b]=1, l[0]=x); keys are sorted.
type Query map[string]any

// Part is one part of a multipart body. Contents may be a string, []byte or
// io.Reader (read once, so retries can resend it).
type Part struct {
	Name     string
	Contents any
	Filename string
	Headers  map[string]string
}

// Middleware wraps the transport of a request, the equivalent of the
// source framework's HTTP library middleware.
type Middleware func(next stdhttp.RoundTripper) stdhttp.RoundTripper

// RoundTripperFunc adapts a function to http.RoundTripper.
type RoundTripperFunc func(r *stdhttp.Request) (*stdhttp.Response, error)

// RoundTrip calls f.
func (f RoundTripperFunc) RoundTrip(r *stdhttp.Request) (*stdhttp.Response, error) { return f(r) }

type bodyFormat uint8

const (
	formatJSON bodyFormat = iota
	formatForm
	formatMultipart
	formatBody
)

// RetryOption configures Retry.
type RetryOption func(p *PendingRequest)

// RetryWhen retries only when fn returns true. err is a *RequestError or a
// *ConnectionError; fn may change the pending request (a new token, for
// example) before the next attempt.
func RetryWhen(fn func(err error, p *PendingRequest) bool) RetryOption {
	return func(p *PendingRequest) { p.retryWhen = fn }
}

// RetryBackoff sleeps for the given durations between attempts; the number
// of attempts becomes len(delays)+1.
func RetryBackoff(delays ...time.Duration) RetryOption {
	return func(p *PendingRequest) {
		p.backoff = slices.Clone(delays)
		p.tries = len(delays) + 1
	}
}

// RetryDelay computes the sleep before the next attempt from the attempt
// number (starting at 1) and the error.
func RetryDelay(fn func(attempt int, err error) time.Duration) RetryOption {
	return func(p *PendingRequest) { p.retryDelay = fn }
}

// RetryThrow sets whether a failed response is returned as a
// *RequestError once the retries are exhausted (the default) or returned as
// a plain response.
func RetryThrow(throw bool) RetryOption { return func(p *PendingRequest) { p.retryThrow = throw } }

// PendingRequest builds and sends a request, the source framework's
// PendingRequest. Its methods change and return the same value, so a
// PendingRequest must not be shared between goroutines; get a new one from
// New for each request (or each goroutine).
type PendingRequest struct {
	f            *Factory
	baseURL      string
	headers      stdhttp.Header
	query        Query
	urlParams    map[string]any
	format       bodyFormat
	pendingBody  []byte
	files        []Part
	user, pass   string
	basic        bool
	digest       bool
	cookies      map[string]string
	cookieDomain string
	noRedirects  bool
	maxRedirects int
	insecure     bool
	timeout      time.Duration
	connTimeout  time.Duration
	tries        int
	sleep        time.Duration
	backoff      []time.Duration
	retryDelay   func(int, error) time.Duration
	retryWhen    func(error, *PendingRequest) bool
	retryThrow   bool
	throw        bool
	throwFns     []func(*Response, *RequestError)
	throwIf      func(*Response) bool
	before       []func(*Request)
	middleware   []Middleware
	transport    stdhttp.RoundTripper
	sink         io.Writer
	stream       bool
	stubs        []stub
	truncate     *int
	pool         *Pool
	poolKey      string
}

func newPendingRequest(f *Factory) *PendingRequest {
	p := &PendingRequest{
		f:            f,
		headers:      stdhttp.Header{},
		timeout:      DefaultTimeout,
		connTimeout:  DefaultConnectTimeout,
		maxRedirects: DefaultMaxRedirects,
		tries:        1,
		retryThrow:   true,
	}
	return p.AsJSON()
}

// BaseURL sets the URL that relative request URLs are resolved against.
func (p *PendingRequest) BaseURL(u string) *PendingRequest { p.baseURL = u; return p }

// WithURLParameters sets the values of URI template expressions in the
// URL: {name} (percent-encoded) and {+name} (reserved characters kept).
func (p *PendingRequest) WithURLParameters(params map[string]any) *PendingRequest {
	if p.urlParams == nil {
		p.urlParams = map[string]any{}
	}
	maps.Copy(p.urlParams, params)
	return p
}

// WithHeaders adds headers; values are appended to existing ones, as in the
// source framework.
func (p *PendingRequest) WithHeaders(h map[string]string) *PendingRequest {
	for _, k := range sortedKeys(h) {
		p.headers.Add(k, h[k])
	}
	return p
}

// WithHeader appends values to a header.
func (p *PendingRequest) WithHeader(name string, values ...string) *PendingRequest {
	for _, v := range values {
		p.headers.Add(name, v)
	}
	return p
}

// ReplaceHeaders sets headers, replacing existing values.
func (p *PendingRequest) ReplaceHeaders(h map[string]string) *PendingRequest {
	for k, v := range h {
		p.headers.Set(k, v)
	}
	return p
}

// Accept sets the Accept header.
func (p *PendingRequest) Accept(contentType string) *PendingRequest {
	p.headers.Set("Accept", contentType)
	return p
}

// AcceptJSON sets the Accept header to application/json.
func (p *PendingRequest) AcceptJSON() *PendingRequest { return p.Accept("application/json") }

// ContentType sets the Content-Type header.
func (p *PendingRequest) ContentType(ct string) *PendingRequest {
	p.headers.Set("Content-Type", ct)
	return p
}

// AsJSON sends data as JSON (the default).
func (p *PendingRequest) AsJSON() *PendingRequest {
	p.format = formatJSON
	return p.ContentType("application/json")
}

// AsForm sends data as a URL-encoded form.
func (p *PendingRequest) AsForm() *PendingRequest {
	p.format = formatForm
	return p.ContentType("application/x-www-form-urlencoded")
}

// AsMultipart sends data as multipart/form-data.
func (p *PendingRequest) AsMultipart() *PendingRequest {
	p.format = formatMultipart
	return p
}

// Attach adds a file part and switches to a multipart body. contents may
// be a string, []byte or io.Reader.
func (p *PendingRequest) Attach(name string, contents any, filename string, headers ...map[string]string) *PendingRequest {
	part := Part{Name: name, Contents: contents, Filename: filename}
	if len(headers) > 0 {
		part.Headers = headers[0]
	}
	p.files = append(p.files, part)
	return p.AsMultipart()
}

// WithBody sends body as is with the given content type (application/json
// by default); data passed to the verb is then ignored.
func (p *PendingRequest) WithBody(body any, contentType ...string) *PendingRequest {
	switch b := body.(type) {
	case []byte:
		p.pendingBody = b
	case string:
		p.pendingBody = []byte(b)
	case io.Reader:
		p.pendingBody, _ = io.ReadAll(b)
	default:
		p.pendingBody = fmt.Append(nil, b)
	}
	p.format = formatBody
	ct := "application/json"
	if len(contentType) > 0 {
		ct = contentType[0]
	}
	return p.ContentType(ct)
}

// WithQueryParameters adds query parameters to every request sent with p.
func (p *PendingRequest) WithQueryParameters(q Query) *PendingRequest {
	if p.query == nil {
		p.query = Query{}
	}
	maps.Copy(p.query, q)
	return p
}

// WithBasicAuth sends HTTP basic credentials.
func (p *PendingRequest) WithBasicAuth(user, pass string) *PendingRequest {
	p.user, p.pass, p.basic, p.digest = user, pass, true, false
	return p
}

// WithDigestAuth answers HTTP digest challenges with the credentials.
func (p *PendingRequest) WithDigestAuth(user, pass string) *PendingRequest {
	p.user, p.pass, p.digest, p.basic = user, pass, true, false
	return p
}

// WithToken sends an Authorization header; the type defaults to Bearer.
func (p *PendingRequest) WithToken(token string, typ ...string) *PendingRequest {
	t := "Bearer"
	if len(typ) > 0 {
		t = typ[0]
	}
	p.headers.Set("Authorization", strings.TrimSpace(t+" "+token))
	return p
}

// WithUserAgent sets the User-Agent header.
func (p *PendingRequest) WithUserAgent(ua string) *PendingRequest {
	p.headers.Set("User-Agent", ua)
	return p
}

// WithCookies sends cookies to requests for the domain (a host name or a
// URL); an empty domain sends them to every host.
func (p *PendingRequest) WithCookies(cookies map[string]string, domain string) *PendingRequest {
	if p.cookies == nil {
		p.cookies = map[string]string{}
	}
	maps.Copy(p.cookies, cookies)
	p.cookieDomain = domain
	return p
}

// WithoutRedirecting returns redirect responses instead of following them.
func (p *PendingRequest) WithoutRedirecting() *PendingRequest { p.noRedirects = true; return p }

// MaxRedirects sets how many redirects are followed (5 by default); more
// give a *ConnectionError.
func (p *PendingRequest) MaxRedirects(n int) *PendingRequest { p.maxRedirects = n; return p }

// WithoutVerifying skips TLS certificate verification.
func (p *PendingRequest) WithoutVerifying() *PendingRequest { p.insecure = true; return p }

// Timeout bounds the whole request, including reading the body (30s by
// default; 0 means none).
func (p *PendingRequest) Timeout(d time.Duration) *PendingRequest { p.timeout = d; return p }

// ConnectTimeout bounds establishing the connection (10s by default).
func (p *PendingRequest) ConnectTimeout(d time.Duration) *PendingRequest {
	p.connTimeout = d
	return p
}

// Retry makes up to times attempts, sleeping between them. Failed
// responses (4xx, 5xx) and connection errors are retried; when the attempts
// are exhausted a failed response is returned as a *RequestError unless
// RetryThrow(false) is given. Sleeps go through support.Sleep, which tests
// can fake.
func (p *PendingRequest) Retry(times int, sleep time.Duration, opts ...RetryOption) *PendingRequest {
	p.tries, p.sleep = max(times, 1), sleep
	for _, o := range opts {
		o(p)
	}
	return p
}

// WithMiddleware adds transport middleware; the first added runs first.
func (p *PendingRequest) WithMiddleware(mw ...Middleware) *PendingRequest {
	p.middleware = append(p.middleware, mw...)
	return p
}

// WithRequestMiddleware adds middleware that may replace the outgoing
// request.
func (p *PendingRequest) WithRequestMiddleware(fn func(r *stdhttp.Request) *stdhttp.Request) *PendingRequest {
	return p.WithMiddleware(requestMiddleware(fn))
}

// WithResponseMiddleware adds middleware that may replace the response.
func (p *PendingRequest) WithResponseMiddleware(fn func(r *stdhttp.Response) *stdhttp.Response) *PendingRequest {
	return p.WithMiddleware(responseMiddleware(fn))
}

// BeforeSending registers a callback that runs just before the request is
// sent (after middleware); it may change the request's headers.
func (p *PendingRequest) BeforeSending(fn func(r *Request)) *PendingRequest {
	p.before = append(p.before, fn)
	return p
}

// WithTransport sends through rt instead of the factory's transport.
func (p *PendingRequest) WithTransport(rt stdhttp.RoundTripper) *PendingRequest {
	p.transport = rt
	return p
}

// Throw makes failed responses return a *RequestError (the response stays
// available on it); the callbacks run first.
func (p *PendingRequest) Throw(callbacks ...func(r *Response, err *RequestError)) *PendingRequest {
	p.throw = true
	p.throwFns = append(p.throwFns, callbacks...)
	return p
}

// ThrowIf calls Throw when cond is true.
func (p *PendingRequest) ThrowIf(cond bool) *PendingRequest {
	if cond {
		return p.Throw()
	}
	return p
}

// ThrowIfFunc throws for failed responses for which fn returns true.
func (p *PendingRequest) ThrowIfFunc(fn func(r *Response) bool) *PendingRequest {
	p.throwIf = fn
	return p.Throw()
}

// ThrowUnless calls Throw when cond is false.
func (p *PendingRequest) ThrowUnless(cond bool) *PendingRequest { return p.ThrowIf(!cond) }

// ThrowUnlessFunc throws for failed responses for which fn returns false.
func (p *PendingRequest) ThrowUnlessFunc(fn func(r *Response) bool) *PendingRequest {
	return p.ThrowIfFunc(func(r *Response) bool { return !fn(r) })
}

// TruncateExceptionsAt sets the RequestError summary length for this
// request.
func (p *PendingRequest) TruncateExceptionsAt(n int) *PendingRequest { p.truncate = &n; return p }

// DontTruncateExceptions puts the whole response in this request's
// RequestError messages.
func (p *PendingRequest) DontTruncateExceptions() *PendingRequest {
	n := -1
	p.truncate = &n
	return p
}

// Sink writes the response body to w instead of keeping it in memory; the
// Response's Body is then empty.
func (p *PendingRequest) Sink(w io.Writer) *PendingRequest { p.sink = w; return p }

// Stream leaves the response body unread: read it with Response.Reader and
// call Response.Close. The timeout still applies until Close.
func (p *PendingRequest) Stream() *PendingRequest { p.stream = true; return p }

// Stub answers this request's matching URLs with fakes, like Factory.Fake
// but only for p.
func (p *PendingRequest) Stub(rules ...any) *PendingRequest {
	p.stubs = append(p.stubs, compileRules(rules, nil)...)
	return p
}

// Get sends a GET request; the query parameters are added to the URL.
func (p *PendingRequest) Get(ctx context.Context, url string, query ...Query) (*Response, error) {
	return p.send(ctx, stdhttp.MethodGet, url, mergeQueries(query), nil, false)
}

// Head sends a HEAD request.
func (p *PendingRequest) Head(ctx context.Context, url string, query ...Query) (*Response, error) {
	return p.send(ctx, stdhttp.MethodHead, url, mergeQueries(query), nil, false)
}

// Post sends a POST request with optional data, encoded as JSON (default),
// a form or multipart.
func (p *PendingRequest) Post(ctx context.Context, url string, data ...any) (*Response, error) {
	return p.send(ctx, stdhttp.MethodPost, url, nil, firstData(data), true)
}

// Put sends a PUT request.
func (p *PendingRequest) Put(ctx context.Context, url string, data ...any) (*Response, error) {
	return p.send(ctx, stdhttp.MethodPut, url, nil, firstData(data), true)
}

// Patch sends a PATCH request.
func (p *PendingRequest) Patch(ctx context.Context, url string, data ...any) (*Response, error) {
	return p.send(ctx, stdhttp.MethodPatch, url, nil, firstData(data), true)
}

// Delete sends a DELETE request.
func (p *PendingRequest) Delete(ctx context.Context, url string, data ...any) (*Response, error) {
	return p.send(ctx, stdhttp.MethodDelete, url, nil, firstData(data), true)
}

// Send sends a request with any method; data is encoded as for Post.
func (p *PendingRequest) Send(ctx context.Context, method, url string, data any) (*Response, error) {
	return p.send(ctx, strings.ToUpper(method), url, nil, data, true)
}

func firstData(d []any) any {
	if len(d) == 0 {
		return nil
	}
	return d[0]
}

func mergeQueries(qs []Query) Query {
	if len(qs) == 0 {
		return nil
	}
	out := Query{}
	for _, q := range qs {
		maps.Copy(out, q)
	}
	return out
}

func (p *PendingRequest) send(ctx context.Context, method, rawURL string, query Query, data any, hasBody bool) (*Response, error) {
	if p.pool != nil {
		p.pool.add(p.poolKey, func() (*Response, error) {
			q := p.pool
			p.pool = nil
			defer func() { p.pool = q }()
			return p.send(ctx, method, rawURL, query, data, hasBody)
		})
		return nil, ErrQueued
	}
	full := p.buildURL(rawURL, query)
	var body []byte
	var contentType string
	if hasBody {
		var err error
		body, contentType, err = p.encodeBody(data)
		if err != nil {
			return nil, err
		}
	}
	f := p.factoryFor(ctx)
	client := f.httpClient(ctx, p)

	attempts := max(p.tries, 1)
	for attempt := 1; ; attempt++ {
		resp, req, err := p.attempt(ctx, client, method, full, body, contentType)
		if err != nil {
			var stray *StrayRequestError
			if errors.As(err, &stray) {
				return nil, stray
			}
			if errors.Is(err, ErrSequenceEmpty) {
				return nil, ErrSequenceEmpty
			}
			var lerr *listenerError
			if errors.As(err, &lerr) {
				return nil, lerr.err
			}
			cerr := &ConnectionError{Request: req, Err: unwrapURLError(err)}
			if lerr := f.connectionFailed(ctx, req, cerr); lerr != nil {
				return nil, lerr
			}
			if attempt < attempts && ctx.Err() == nil && (p.retryWhen == nil || p.retryWhen(cerr, p)) {
				if serr := p.sleepBefore(ctx, attempt, cerr); serr != nil {
					return nil, cerr
				}
				continue
			}
			return nil, cerr
		}
		if lerr := f.responseReceived(ctx, req, resp); lerr != nil {
			return nil, lerr
		}
		if !resp.Failed() {
			return resp, nil
		}
		rerr := newRequestError(resp, p.truncate)
		if attempt < attempts && (p.retryWhen == nil || p.retryWhen(rerr, p)) {
			if serr := p.sleepBefore(ctx, attempt, rerr); serr != nil {
				return resp, serr
			}
			continue
		}
		if p.throw && (p.throwIf == nil || p.throwIf(resp)) {
			for _, fn := range p.throwFns {
				fn(resp, rerr)
			}
			return resp, rerr
		}
		if attempts > 1 && p.retryThrow {
			return resp, rerr
		}
		return resp, nil
	}
}

func (p *PendingRequest) sleepBefore(ctx context.Context, attempt int, err error) error {
	d := p.sleep
	switch {
	case attempt-1 < len(p.backoff):
		d = p.backoff[attempt-1]
	case p.retryDelay != nil:
		d = p.retryDelay(attempt, err)
	}
	if d <= 0 {
		return ctx.Err()
	}
	return support.Sleep(ctx, d)
}

func unwrapURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

func (p *PendingRequest) buildURL(raw string, query Query) string {
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = strings.TrimLeft(strings.TrimRight(p.baseURL, "/")+"/"+strings.TrimLeft(raw, "/"), "/")
	}
	// As in the source framework, braces are only expanded when URL
	// parameters were given.
	if len(p.urlParams) > 0 {
		raw = expandTemplate(raw, p.urlParams)
	}
	merged := p.query
	if len(query) > 0 {
		merged = maps.Clone(p.query)
		if merged == nil {
			merged = Query{}
		}
		maps.Copy(merged, query)
	}
	if len(merged) == 0 {
		return raw
	}
	qs := arr.Query(map[string]any(merged))
	if qs == "" {
		return raw
	}
	frag := ""
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw, frag = raw[:i], raw[i:]
	}
	if strings.Contains(raw, "?") {
		return raw + "&" + qs + frag
	}
	return raw + "?" + qs + frag
}

func (p *PendingRequest) encodeBody(data any) ([]byte, string, error) {
	switch p.format {
	case formatBody:
		return p.pendingBody, "", nil
	case formatForm:
		return []byte(encodeForm(data)), "", nil
	case formatMultipart:
		return p.encodeMultipart(data)
	}
	if data == nil {
		return nil, "", nil
	}
	switch d := data.(type) {
	case []byte:
		return d, "", nil
	case json.RawMessage:
		return d, "", nil
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, "", fmt.Errorf("client: encode JSON body: %w", err)
	}
	return b, "", nil
}

func encodeForm(data any) string {
	switch d := data.(type) {
	case nil:
		return ""
	case string:
		return d
	case url.Values:
		return d.Encode()
	case map[string]string:
		v := url.Values{}
		for k, s := range d {
			v.Set(k, s)
		}
		return v.Encode()
	case Query:
		return strings.ReplaceAll(arr.Query(map[string]any(d)), "%20", "+")
	}
	return strings.ReplaceAll(arr.Query(data), "%20", "+")
}

func (p *PendingRequest) encodeMultipart(data any) ([]byte, string, error) {
	parts := slices.Clone(p.files)
	switch d := data.(type) {
	case nil:
	case []Part:
		parts = append(slices.Clone(d), parts...)
	case map[string]any:
		var fields []Part
		for _, k := range sortedKeys(d) {
			fields = append(fields, Part{Name: k, Contents: d[k]})
		}
		parts = append(fields, parts...)
	case map[string]string:
		var fields []Part
		for _, k := range sortedKeys(d) {
			fields = append(fields, Part{Name: k, Contents: d[k]})
		}
		parts = append(fields, parts...)
	default:
		return nil, "", fmt.Errorf("client: unsupported multipart data %T", data)
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, part := range parts {
		h := textproto.MIMEHeader{}
		disp := fmt.Sprintf(`form-data; name="%s"`, escapeQuotes(part.Name))
		if part.Filename != "" {
			disp += fmt.Sprintf(`; filename="%s"`, escapeQuotes(part.Filename))
		}
		h.Set("Content-Disposition", disp)
		for k, v := range part.Headers {
			h.Set(k, v)
		}
		if part.Filename != "" && h.Get("Content-Type") == "" {
			h.Set("Content-Type", "application/octet-stream")
		}
		pw, err := w.CreatePart(h)
		if err != nil {
			return nil, "", err
		}
		if err := writeContents(pw, part.Contents); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

func writeContents(w io.Writer, c any) error {
	var err error
	switch v := c.(type) {
	case nil:
	case string:
		_, err = io.WriteString(w, v)
	case []byte:
		_, err = w.Write(v)
	case io.Reader:
		_, err = io.Copy(w, v)
	default:
		_, err = fmt.Fprint(w, v)
	}
	return err
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

func escapeQuotes(s string) string { return quoteEscaper.Replace(s) }

func (p *PendingRequest) attempt(ctx context.Context, client *stdhttp.Client, method, full string, body []byte, contentType string) (*Response, *Request, error) {
	actx, cancel := ctx, context.CancelFunc(func() {})
	if p.timeout > 0 {
		actx, cancel = context.WithTimeout(ctx, p.timeout)
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := stdhttp.NewRequestWithContext(actx, method, full, reader)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if body != nil {
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	}
	req.Header = p.headers.Clone()
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if p.basic {
		req.SetBasicAuth(p.user, p.pass)
	}
	sent := p.applyCookies(req)
	view := &Request{raw: req, body: body}

	if err := actx.Err(); err != nil {
		cancel()
		return nil, view, err // fakes would answer a canceled request otherwise
	}
	start := time.Now()
	raw, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, view, err
	}
	resp := &Response{raw: raw, cookies: sent, truncate: p.truncate}
	switch {
	case p.stream:
		resp.stream, resp.cancel = raw.Body, cancel
	case p.sink != nil:
		_, err = io.Copy(p.sink, raw.Body)
		_ = raw.Body.Close()
		cancel()
		resp.read = true
	default:
		resp.body, err = io.ReadAll(raw.Body)
		_ = raw.Body.Close()
		cancel()
		resp.read = true
	}
	if err != nil {
		return nil, view, err
	}
	resp.stats = TransferStats{URL: raw.Request.URL, Duration: time.Since(start)}
	return resp, view, nil
}

func (p *PendingRequest) applyCookies(req *stdhttp.Request) []*stdhttp.Cookie {
	if len(p.cookies) == 0 {
		return nil
	}
	domain := p.cookieDomain
	host := domain
	if u, err := url.Parse(domain); err == nil && u.Host != "" {
		host = u.Hostname()
	}
	var out []*stdhttp.Cookie
	for _, k := range sortedKeys(p.cookies) {
		ck := &stdhttp.Cookie{Name: k, Value: p.cookies[k], Domain: domain}
		out = append(out, ck)
		h := strings.TrimPrefix(host, ".")
		if h == "" || req.URL.Hostname() == h || strings.HasSuffix(req.URL.Hostname(), "."+h) {
			req.AddCookie(&stdhttp.Cookie{Name: k, Value: p.cookies[k]})
		}
	}
	return out
}

func requestMiddleware(fn func(*stdhttp.Request) *stdhttp.Request) Middleware {
	return func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
		return RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
			if nr := fn(r); nr != nil {
				r = nr
			}
			return next.RoundTrip(r)
		})
	}
}

func responseMiddleware(fn func(*stdhttp.Response) *stdhttp.Response) Middleware {
	return func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
		return RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
			resp, err := next.RoundTrip(r)
			if err != nil {
				return resp, err
			}
			if nr := fn(resp); nr != nil {
				resp = nr
			}
			return resp, nil
		})
	}
}
