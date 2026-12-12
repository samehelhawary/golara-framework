package routing

import (
	"errors"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

// Source: BindingRegistrar::getBindingCallback, as broadcasting uses it to
// bind channel parameters.
func TestResolveBinding(t *testing.T) {
	r := New()
	RegisterBinding(r, "user", func(_ *http.Ctx, b Binding) (string, error) {
		if b.Value == "0" {
			return "", errors.New("missing")
		}
		return "user " + b.Value + " (" + b.Param + ")", nil
	})
	c := httpKit.Acquire(httptest.NewRecorder(), httptest.NewRequest(stdhttp.MethodGet, "/", nil))
	defer httpKit.Release(c)
	if v, bound, err := r.ResolveBinding(c, "user", "7"); !bound || err != nil || v != "user 7 (user)" {
		t.Errorf("bound = %v %v %v", v, bound, err)
	}
	if _, bound, err := r.ResolveBinding(c, "user", "0"); !bound || err == nil {
		t.Errorf("error = %v %v", bound, err)
	}
	if v, bound, err := r.ResolveBinding(c, "post", "1"); bound || err != nil || v != nil {
		t.Errorf("unbound = %v %v %v", v, bound, err)
	}
}
