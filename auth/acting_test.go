package auth_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
)

func TestWithActingAs(t *testing.T) {
	p := newProvider()
	m := newManager(p, events.New())
	taylor, abigail := p.users[0], p.users[1]

	ctx := auth.WithActingAs(context.Background(), taylor, "web")
	ctx = auth.WithActingAs(ctx, abigail, "api")
	r := httptest.NewRequestWithContext(ctx, "GET", "/", nil)
	c := http.AcquireCtx(httptest.NewRecorder(), r)
	defer http.ReleaseCtx(c)

	// The latest guard is the default; each guard has its own user.
	if got := m.DefaultGuard(c); got != "api" {
		t.Errorf("default guard = %s", got)
	}
	if u, err := m.User(c); err != nil || u != abigail {
		t.Errorf("default user = %v, %v", u, err)
	}
	if u, err := m.User(c, "web"); err != nil || u != taylor {
		t.Errorf("web user = %v, %v", u, err)
	}

	plain := http.AcquireCtx(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	defer http.ReleaseCtx(plain)
	if m.DefaultGuard(plain) != "web" {
		t.Errorf("a request without the hook keeps the default guard")
	}
}
