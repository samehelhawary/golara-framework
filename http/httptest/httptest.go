// Package httptest provides request builders and response assertions for
// testing Golara HTTP handlers, in the spirit of the source framework's
// TestResponse. It wraps the standard library's net/http/httptest.
package httptest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	stdhttp "net/http"
	stdhttptest "net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/arr"
)

// NewRequest returns a server request for target with the given body. body
// may be nil, a string, a []byte or an io.Reader.
func NewRequest(method, target string, body any) *stdhttp.Request {
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	case []byte:
		r = bytes.NewReader(b)
	case io.Reader:
		r = b
	default:
		panic(fmt.Sprintf("httptest: unsupported body type %T", body))
	}
	return stdhttptest.NewRequest(method, target, r)
}

// JSONRequest returns a request whose body is v encoded as JSON, with JSON
// Content-Type and Accept headers.
func JSONRequest(method, target string, v any) *stdhttp.Request {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("httptest: encode JSON body: %v", err))
	}
	r := NewRequest(method, target, b)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	return r
}

// FormRequest returns a request with an application/x-www-form-urlencoded
// body.
func FormRequest(method, target string, form map[string]string) *stdhttp.Request {
	var b strings.Builder
	first := true
	for k, v := range form {
		if !first {
			b.WriteByte('&')
		}
		first = false
		b.WriteString(urlEscape(k) + "=" + urlEscape(v))
	}
	r := NewRequest(method, target, b.String())
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func urlEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("-_.~[]", c) >= 0:
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Response is a recorded response with assertion helpers.
type Response struct {
	*stdhttptest.ResponseRecorder
	t testing.TB
}

// Serve runs h for r and records the response.
func Serve(t testing.TB, h stdhttp.Handler, r *stdhttp.Request) *Response {
	t.Helper()
	rec := stdhttptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return &Response{ResponseRecorder: rec, t: t}
}

// Call runs a Golara handler for r, with the default error writer, and
// records the response.
func Call(t testing.TB, h http.Handler, r *stdhttp.Request) *Response {
	t.Helper()
	return Serve(t, http.StdHandler(h, nil), r)
}

// AssertStatus fails the test unless the status is code.
func (r *Response) AssertStatus(code int) *Response {
	r.t.Helper()
	if r.Code != code {
		r.t.Errorf("status = %d, want %d; body: %s", r.Code, code, r.Body.String())
	}
	return r
}

// AssertOK asserts a 200 status.
func (r *Response) AssertOK() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusOK)
}

// AssertOk asserts a 200 status. It is AssertOK spelled as the testing
// package spells it, so the same chain works on both responses.
func (r *Response) AssertOk() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusOK)
}

// AssertHeader fails the test unless header key has value.
func (r *Response) AssertHeader(key, value string) *Response {
	r.t.Helper()
	if got := r.Header().Get(key); got != value {
		r.t.Errorf("header %s = %q, want %q", key, got, value)
	}
	return r
}

// AssertSee fails the test unless the body contains every s.
func (r *Response) AssertSee(s ...string) *Response {
	r.t.Helper()
	for _, want := range s {
		if !strings.Contains(r.Body.String(), want) {
			r.t.Errorf("body does not contain %q; body: %s", want, r.Body.String())
		}
	}
	return r
}

// AssertDontSee fails the test when the body contains any s.
func (r *Response) AssertDontSee(s ...string) *Response {
	r.t.Helper()
	for _, bad := range s {
		if strings.Contains(r.Body.String(), bad) {
			r.t.Errorf("body unexpectedly contains %q", bad)
		}
	}
	return r
}

// JSON decodes the body as JSON.
func (r *Response) JSON() any {
	r.t.Helper()
	var v any
	if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
		r.t.Fatalf("response is not JSON: %v; body: %s", err, r.Body.String())
	}
	return v
}

// AssertJSON fails the test unless the JSON value at the dotted path equals
// want. It is AssertJSONPath under its first name; the testing package's
// AssertJSON matches a whole document instead, so prefer AssertJSONPath in
// code that uses both.
func (r *Response) AssertJSON(path string, want any) *Response {
	r.t.Helper()
	return r.AssertJSONPath(path, want)
}

// AssertJSONPath fails the test unless the JSON value at the dotted path
// equals want, or satisfies it when want is a func(v any) bool. Numbers
// decode as float64, so compare with float64 or int. It has the name and
// arguments of the testing package's AssertJSONPath.
func (r *Response) AssertJSONPath(path string, want any) *Response {
	r.t.Helper()
	got, ok := arr.Get(r.JSON(), path)
	if !ok {
		r.t.Errorf("JSON path %q is missing; body: %s", path, r.Body.String())
		return r
	}
	if fn, isFn := want.(func(v any) bool); isFn {
		if !fn(got) {
			r.t.Errorf("JSON %s = %v does not satisfy the check", path, got)
		}
		return r
	}
	if n, isInt := want.(int); isInt {
		want = float64(n)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		r.t.Errorf("JSON %s = %v, want %v", path, got, want)
	}
	return r
}
