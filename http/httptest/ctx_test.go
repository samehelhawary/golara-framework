package httptest

import (
	stdhttptest "net/http/httptest"
	"testing"
)

func TestNewCtx(t *testing.T) {
	w := stdhttptest.NewRecorder()
	c := NewCtx(t, w, NewRequest("GET", "/posts/1", nil), WithParam("post", "1"))
	if c.Param("post") != "1" || c.Session() != nil {
		t.Errorf("param = %q, session = %v", c.Param("post"), c.Session())
	}
	if err := c.String(201, "made"); err != nil || w.Code != 201 || w.Body.String() != "made" {
		t.Errorf("write: %v %d %q", err, w.Code, w.Body.String())
	}

	bare := NewCtx(t, nil, NewRequest("GET", "/", nil))
	if bare.W == nil {
		t.Error("nil writer must get a recorder")
	}
}
