package http

import (
	stdhttp "net/http"
	"testing"
	"time"
)

func TestRequestAndResponseAccessors(t *testing.T) {
	c, _ := newCtx(t, req("GET", "/", nil))
	if c.Request() != c.R || c.Response() != c.W {
		t.Error("Request/Response must return R and W")
	}
}

func TestNewCookie(t *testing.T) {
	ck := NewCookie("theme", "dark", 60)
	if ck.Name != "theme" || ck.Value != "dark" || ck.Path != "/" || !ck.HttpOnly || ck.SameSite != stdhttp.SameSiteLaxMode {
		t.Errorf("defaults = %+v", ck)
	}
	if ck.MaxAge != 3600 || time.Until(ck.Expires) < 59*time.Minute {
		t.Errorf("lifetime = %d %v", ck.MaxAge, ck.Expires)
	}
	if s := NewCookie("s", "v", 0); s.MaxAge != 0 || !s.Expires.IsZero() {
		t.Errorf("session cookie = %+v", s)
	}
}
