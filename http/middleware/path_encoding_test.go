package middleware

import (
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

func TestValidatePathEncoding(t *testing.T) {
	// Source: ValidatePathEncodingTest
	ok := func(c *http.Ctx) error { return c.String(200, "ok") }
	for _, tt := range []struct {
		target string
		want   int
	}{
		{"/caf%C3%A9", 200},
		{"/plain/path", 200},
		{"/bad%C3%28", 400},
		{"/bad%FF", 400},
	} {
		w := httptest.NewRecorder()
		h := http.StdHandler(ValidatePathEncoding()(ok), nil)
		h.ServeHTTP(w, httptest.NewRequest("GET", tt.target, nil))
		if w.Code != tt.want {
			t.Errorf("%s: got %d, want %d", tt.target, w.Code, tt.want)
		}
	}
	if errors.StatusOf(ErrMalformedURL) != 400 {
		t.Error("ErrMalformedURL should be a 400")
	}
}
