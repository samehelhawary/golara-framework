package client

import (
	"bytes"
	"encoding/json"
	"io"
	stdhttp "net/http"
	"net/url"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/support/arr"
)

// TransferStats describes one transfer, the equivalent of the source
// framework's handler stats.
type TransferStats struct {
	// URL is the effective URL, after redirects.
	URL *url.URL
	// Duration is the time from sending the request to receiving the whole
	// response (or the headers, for streamed responses).
	Duration time.Duration
}

// Response is a received HTTP response. Its body has been read and closed,
// unless the request asked for a stream (PendingRequest.Stream).
type Response struct {
	raw     *stdhttp.Response
	body    []byte
	read    bool
	stream  io.ReadCloser
	cancel  func()
	stats   TransferStats
	cookies []*stdhttp.Cookie

	jsonOnce sync.Once
	decoded  any
	jsonErr  error
	truncate *int
}

func newResponse(raw *stdhttp.Response, body []byte) *Response {
	return &Response{raw: raw, body: body, read: true}
}

// Raw returns the underlying net/http response. Its Body is already
// consumed unless the response is streamed.
func (r *Response) Raw() *stdhttp.Response { return r.raw }

func (r *Response) streaming() bool { return !r.read }

// Reader returns the body as a stream. For a streamed response this is the
// live connection; read it once and call Close.
func (r *Response) Reader() io.Reader {
	if !r.read && r.stream != nil {
		return r.stream
	}
	return bytes.NewReader(r.body)
}

// Bytes returns the body. For a streamed response the first call reads the
// rest of the stream.
func (r *Response) Bytes() []byte {
	if !r.read {
		r.read = true
		if r.stream != nil {
			b, _ := io.ReadAll(r.stream)
			r.body = b
			_ = r.Close()
		}
	}
	return r.body
}

// Body returns the body as a string.
func (r *Response) Body() string { return string(r.Bytes()) }

func (r *Response) parseJSON() (any, error) {
	r.jsonOnce.Do(func() {
		b := r.Bytes()
		if len(bytes.TrimSpace(b)) == 0 {
			return
		}
		r.jsonErr = json.Unmarshal(b, &r.decoded)
	})
	return r.decoded, r.jsonErr
}

// JSON decodes the body as JSON. With a key it returns the value at that
// dot path ("data.0.name"). It returns nil when the body is not JSON or the
// key is missing, as the source framework does.
func (r *Response) JSON(key ...string) any {
	v, err := r.parseJSON()
	if err != nil {
		return nil
	}
	if len(key) == 0 || key[0] == "" {
		return v
	}
	got, _ := arr.Get(v, key[0])
	return got
}

// JSONOr returns the value at key, or def when it is missing.
func (r *Response) JSONOr(key string, def any) any {
	v, err := r.parseJSON()
	if err != nil {
		return def
	}
	return arr.GetOr(v, key, def)
}

// Decode unmarshals the JSON body into v.
func (r *Response) Decode(v any) error { return json.Unmarshal(r.Bytes(), v) }

// Collect returns the JSON value at key (or the whole body) as a list: a
// JSON array as is, an object's values in key order, a scalar as a
// one-element list, and nothing as an empty list.
func (r *Response) Collect(key ...string) []any {
	switch v := r.JSON(key...).(type) {
	case nil:
		return []any{}
	case []any:
		return v
	case map[string]any:
		out := make([]any, 0, len(v))
		for _, k := range sortedKeys(v) {
			out = append(out, v[k])
		}
		return out
	default:
		return []any{v}
	}
}

// Status returns the status code.
func (r *Response) Status() int { return r.raw.StatusCode }

// Reason returns the reason phrase ("Not Found").
func (r *Response) Reason() string { return statusReason(r.raw.StatusCode, r.raw.Status) }

// EffectiveURI returns the URL of the final request, after redirects.
func (r *Response) EffectiveURI() *url.URL {
	if r.raw.Request != nil {
		return r.raw.Request.URL
	}
	return r.stats.URL
}

// Header returns the first value of a response header.
func (r *Response) Header(name string) string { return r.raw.Header.Get(name) }

// Headers returns the response headers.
func (r *Response) Headers() stdhttp.Header { return r.raw.Header }

// Cookies returns the cookies the request sent with WithCookies followed by
// those the response sets.
func (r *Response) Cookies() []*stdhttp.Cookie {
	return append(append([]*stdhttp.Cookie(nil), r.cookies...), r.raw.Cookies()...)
}

// TransferStats returns the transfer statistics.
func (r *Response) TransferStats() TransferStats { return r.stats }

// Successful reports a 2xx status.
func (r *Response) Successful() bool { return r.Status() >= 200 && r.Status() < 300 }

// Redirect reports a 3xx status.
func (r *Response) Redirect() bool { return r.Status() >= 300 && r.Status() < 400 }

// Failed reports a 4xx or 5xx status.
func (r *Response) Failed() bool { return r.ClientError() || r.ServerError() }

// ClientError reports a 4xx status.
func (r *Response) ClientError() bool { return r.Status() >= 400 && r.Status() < 500 }

// ServerError reports a 5xx status.
func (r *Response) ServerError() bool { return r.Status() >= 500 }

// OK reports a 200 status.
func (r *Response) OK() bool { return r.Status() == stdhttp.StatusOK }

// Created reports a 201 status.
func (r *Response) Created() bool { return r.Status() == stdhttp.StatusCreated }

// Accepted reports a 202 status.
func (r *Response) Accepted() bool { return r.Status() == stdhttp.StatusAccepted }

// NoContent reports a 204 status (or the given one).
func (r *Response) NoContent(status ...int) bool {
	want := stdhttp.StatusNoContent
	if len(status) > 0 {
		want = status[0]
	}
	return r.Status() == want && len(r.Bytes()) == 0
}

// MovedPermanently reports a 301 status.
func (r *Response) MovedPermanently() bool { return r.Status() == stdhttp.StatusMovedPermanently }

// Found reports a 302 status.
func (r *Response) Found() bool { return r.Status() == stdhttp.StatusFound }

// NotModified reports a 304 status.
func (r *Response) NotModified() bool { return r.Status() == stdhttp.StatusNotModified }

// BadRequest reports a 400 status.
func (r *Response) BadRequest() bool { return r.Status() == stdhttp.StatusBadRequest }

// Unauthorized reports a 401 status.
func (r *Response) Unauthorized() bool { return r.Status() == stdhttp.StatusUnauthorized }

// PaymentRequired reports a 402 status.
func (r *Response) PaymentRequired() bool { return r.Status() == stdhttp.StatusPaymentRequired }

// Forbidden reports a 403 status.
func (r *Response) Forbidden() bool { return r.Status() == stdhttp.StatusForbidden }

// NotFound reports a 404 status.
func (r *Response) NotFound() bool { return r.Status() == stdhttp.StatusNotFound }

// RequestTimeout reports a 408 status.
func (r *Response) RequestTimeout() bool { return r.Status() == stdhttp.StatusRequestTimeout }

// Conflict reports a 409 status.
func (r *Response) Conflict() bool { return r.Status() == stdhttp.StatusConflict }

// UnprocessableEntity reports a 422 status.
func (r *Response) UnprocessableEntity() bool {
	return r.Status() == stdhttp.StatusUnprocessableEntity
}

// UnprocessableContent reports a 422 status.
func (r *Response) UnprocessableContent() bool { return r.UnprocessableEntity() }

// TooManyRequests reports a 429 status.
func (r *Response) TooManyRequests() bool { return r.Status() == stdhttp.StatusTooManyRequests }

// OnError calls fn when the response failed (4xx or 5xx) and returns the
// response.
func (r *Response) OnError(fn func(r *Response)) *Response {
	if r.Failed() {
		fn(r)
	}
	return r
}

// ToError returns the RequestError for a failed response, or nil.
func (r *Response) ToError() *RequestError {
	if !r.Failed() {
		return nil
	}
	return newRequestError(r, r.truncate)
}

// Throw returns a *RequestError when the response failed, after calling
// each callback with it; otherwise it returns nil.
func (r *Response) Throw(callbacks ...func(r *Response, err *RequestError)) error {
	e := r.ToError()
	if e == nil {
		return nil
	}
	for _, fn := range callbacks {
		fn(r, e)
	}
	return e
}

// ThrowIf returns Throw's result when cond is true.
func (r *Response) ThrowIf(cond bool) error {
	if !cond {
		return nil
	}
	return r.Throw()
}

// ThrowIfStatus returns a *RequestError when the status is one of codes.
func (r *Response) ThrowIfStatus(codes ...int) error {
	for _, c := range codes {
		if r.Status() == c {
			return newRequestError(r, r.truncate)
		}
	}
	return nil
}

// ThrowUnlessStatus returns a *RequestError unless the status is one of
// codes.
func (r *Response) ThrowUnlessStatus(codes ...int) error {
	for _, c := range codes {
		if r.Status() == c {
			return nil
		}
	}
	return newRequestError(r, r.truncate)
}

// ThrowIfClientError returns a *RequestError for a 4xx status.
func (r *Response) ThrowIfClientError() error { return r.ThrowIf(r.ClientError()) }

// ThrowIfServerError returns a *RequestError for a 5xx status.
func (r *Response) ThrowIfServerError() error { return r.ThrowIf(r.ServerError()) }

// Close closes a streamed body. It is safe to call on any response.
func (r *Response) Close() error {
	var err error
	if r.stream != nil {
		err = r.stream.Close()
		r.stream = nil
	}
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	return err
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}
