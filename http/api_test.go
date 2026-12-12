package http

import (
	stdhttp "net/http"
	"strings"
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

// The deprecated names answer like the ones that replace them.
func TestDeprecatedAliases(t *testing.T) {
	c, _ := newCtx(t, req("GET", "/?q=go&blank=", nil))
	if v, ok := c.QueryValue("q"); !ok || v != "go" {
		t.Errorf("QueryValue = %v %v", v, ok)
	}
	if c.AnyFilled("q", "nope") != c.FilledAny("q", "nope") || c.IsNotFilled("blank") != c.Blank("blank") {
		t.Error("AnyFilled/IsNotFilled differ from FilledAny/Blank")
	}
	if _, ok := c.SessionValue("x"); ok {
		t.Error("SessionValue without a session")
	}
	if _, ok := c.OldInput("x"); ok {
		t.Error("OldInput without a session")
	}
	if WantsJSON(c, nil) != ErrorWantsJSON(c, nil) {
		t.Error("WantsJSON differs from ErrorWantsJSON")
	}

	j, _ := newCtx(t, req("POST", "/", strings.NewReader(`{"name":"go"}`), "Content-Type", "application/json"))
	type in struct{ Name string }
	if v, err := Bind[in](j); err != nil || v.Name != "go" {
		t.Errorf("Bind = %v %v", v, err)
	}
}
