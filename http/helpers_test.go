package http

import (
	"io"
	stdhttp "net/http"
	stdhttptest "net/http/httptest"
	"strings"
	"testing"
)

// newCtx returns a pooled Ctx for a request, released at test cleanup.
func newCtx(t testing.TB, r *stdhttp.Request) (*Ctx, *stdhttptest.ResponseRecorder) {
	t.Helper()
	rec := stdhttptest.NewRecorder()
	c := acquireCtx(rec, r)
	t.Cleanup(func() { releaseCtx(c) })
	return c, rec
}

func req(method, target string, body io.Reader, headers ...string) *stdhttp.Request {
	r := stdhttptest.NewRequest(method, target, body)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	return r
}

func jsonReq(method, target, body string) *stdhttp.Request {
	return req(method, target, strings.NewReader(body), "Content-Type", "application/json")
}

func formReq(method, target, body string) *stdhttp.Request {
	return req(method, target, strings.NewReader(body), "Content-Type", "application/x-www-form-urlencoded")
}
