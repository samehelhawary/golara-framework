package middleware

import (
	"context"
	stderrors "errors"
	stdhttp "net/http"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/foundation/maintenance"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func ptr[T any](v T) *T { return &v }

func down(t *testing.T, p maintenance.Payload) *maintenance.Memory {
	t.Helper()
	m := maintenance.NewMemory()
	if err := m.Activate(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMaintenanceInactive(t *testing.T) {
	m := PreventRequestsDuringMaintenance(maintenance.NewMemory(), MaintenanceOptions{})
	if res := run(t, m, ok, req("GET", "/")); res.Code != 200 {
		t.Errorf("inactive: %d", res.Code)
	}
}

func TestMaintenanceDefaultResponse(t *testing.T) {
	mode := down(t, maintenance.Payload{Retry: maintenance.RetryAfter(60), Refresh: ptr(15)})
	m := PreventRequestsDuringMaintenance(mode, MaintenanceOptions{Except: []string{"/health", "status/*"}})
	res := run(t, m, ok, req("GET", "/"))
	if res.Code != 503 || res.Body.String() != "Service Unavailable" ||
		res.Header().Get("Retry-After") != "60" || res.Header().Get("Refresh") != "15" {
		t.Errorf("down: %d %q %v", res.Code, res.Body, res.Header())
	}
	for _, p := range []string{"/health", "/status/db"} {
		if res := run(t, m, ok, req("GET", p)); res.Code != 200 {
			t.Errorf("except %s: %d", p, res.Code)
		}
	}
	plain := PreventRequestsDuringMaintenance(down(t, maintenance.Payload{Status: 500}), MaintenanceOptions{})
	res = run(t, plain, ok, req("GET", "/", "Accept", "application/json"))
	if res.Code != 500 || res.Header().Get("Retry-After") != "" || res.Body.String() != `{"message":"Service Unavailable"}` {
		t.Errorf("custom status: %d %v %s", res.Code, res.Header(), res.Body)
	}
}

func TestMaintenancePayloadExceptRedirectAndTemplate(t *testing.T) {
	mode := down(t, maintenance.Payload{Except: []string{"/webhooks/*"}, Redirect: ptr("/maintenance/"), Retry: maintenance.RetryAfter(5)})
	m := PreventRequestsDuringMaintenance(mode, MaintenanceOptions{})
	if res := run(t, m, ok, req("POST", "/webhooks/stripe")); res.Code != 200 {
		t.Errorf("payload except: %d", res.Code)
	}
	res := run(t, m, ok, req("GET", "/dashboard"))
	if res.Code != 302 || res.Header().Get("Location") != "/maintenance" {
		t.Errorf("redirect: %d %v", res.Code, res.Header())
	}
	if res := run(t, m, ok, req("GET", "/maintenance")); res.Code != 503 {
		t.Errorf("redirect target itself: %d", res.Code)
	}
	if res := run(t, m, ok, req("GET", "/dashboard", "Accept", "application/json")); res.Code != 503 {
		t.Errorf("JSON clients are not redirected: %d", res.Code)
	}
	root := PreventRequestsDuringMaintenance(down(t, maintenance.Payload{Redirect: ptr("/")}), MaintenanceOptions{})
	if res := run(t, root, ok, req("GET", "/x")); res.Header().Get("Location") != "/" {
		t.Errorf("redirect to root: %v", res.Header())
	}

	tpl := PreventRequestsDuringMaintenance(down(t, maintenance.Payload{Template: ptr("<h1>Back soon</h1>"), Status: 503, Refresh: ptr(30)}), MaintenanceOptions{})
	res = run(t, tpl, ok, req("GET", "/"))
	if res.Code != 503 || res.Body.String() != "<h1>Back soon</h1>" || res.Header().Get("Refresh") != "30" ||
		res.Header().Get("Content-Type") == "" {
		t.Errorf("template: %d %q %v", res.Code, res.Body, res.Header())
	}
}

func TestMaintenanceBypass(t *testing.T) {
	clock := chrono.NewFake(epoch)
	mode := down(t, maintenance.Payload{Secret: ptr("s3cret")})
	m := PreventRequestsDuringMaintenance(mode, MaintenanceOptions{CookieDomain: "example.com", Secure: true})

	res := run(t, m, ok, withClock(req("GET", "/s3cret"), clock))
	if res.Code != 302 || res.Header().Get("Location") != "/" {
		t.Fatalf("secret visit: %d %v", res.Code, res.Header())
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != maintenance.CookieName || cookies[0].Domain != "example.com" ||
		cookies[0].Path != "/" || !cookies[0].Secure || !cookies[0].HttpOnly ||
		!cookies[0].Expires.Equal(epoch.Add(maintenance.DefaultCookieTTL)) {
		t.Fatalf("bypass cookie: %+v", cookies)
	}

	with := func(r *stdhttp.Request) *stdhttp.Request {
		r.AddCookie(&stdhttp.Cookie{Name: cookies[0].Name, Value: cookies[0].Value})
		return r
	}
	if res := run(t, m, ok, withClock(with(req("GET", "/admin")), clock)); res.Code != 200 {
		t.Errorf("valid cookie: %d", res.Code)
	}
	clock.Travel(13 * time.Hour)
	if res := run(t, m, ok, withClock(with(req("GET", "/admin")), clock)); res.Code != 503 {
		t.Errorf("expired cookie: %d", res.Code)
	}
	if res := run(t, m, ok, req("GET", "/s3cre")); res.Code != 503 {
		t.Errorf("wrong secret: %d", res.Code)
	}

	// With a session, the bypass redirect goes to the intended URL.
	res = run(t, m, ok, req("GET", "/s3cret"), func(c *http.Ctx) { httpKit.SetSession(c, &fakeSession{intended: "/admin"}) })
	if res.Header().Get("Location") != "/admin" {
		t.Errorf("intended redirect: %v", res.Header())
	}
	res = run(t, m, ok, req("GET", "/s3cret"), func(c *http.Ctx) { httpKit.SetSession(c, &fakeSession{}) })
	if res.Header().Get("Location") != "/" {
		t.Errorf("no intended URL: %v", res.Header())
	}
}

type flakyMode struct {
	*maintenance.Memory
	activeErr, dataErr error
	afterData          bool // Active result once Data failed
	dataCalled         bool
}

func (f *flakyMode) Active(ctx context.Context) (bool, error) {
	if f.activeErr != nil {
		return false, f.activeErr
	}
	if f.dataCalled {
		return f.afterData, nil
	}
	return true, nil
}

func (f *flakyMode) Data(context.Context) (maintenance.Payload, error) {
	f.dataCalled = true
	return maintenance.Payload{}, f.dataErr
}

func TestMaintenanceModeErrors(t *testing.T) {
	boom := stderrors.New("disk")
	cases := []struct {
		mode *flakyMode
		want int
	}{
		{&flakyMode{activeErr: boom}, 500},
		{&flakyMode{dataErr: boom, afterData: false}, 200},
		{&flakyMode{dataErr: boom, afterData: true}, 500},
	}
	for i, tc := range cases {
		m := PreventRequestsDuringMaintenance(tc.mode, MaintenanceOptions{})
		if res := run(t, m, ok, req("GET", "/")); res.Code != tc.want {
			t.Errorf("case %d: %d", i, res.Code)
		}
	}
}

// fakeSession implements http.Session with only Pull doing anything.
type fakeSession struct {
	http.Session
	intended string
}

func (s *fakeSession) Pull(key string) (any, bool) {
	if key == "url.intended" && s.intended != "" {
		return s.intended, true
	}
	return nil, false
}

type countingMode struct {
	maintenance.Mode
	calls int
}

func (m *countingMode) Active(ctx context.Context) (bool, error) {
	m.calls++
	return m.Mode.Active(ctx)
}

func TestMaintenanceStateIsCached(t *testing.T) {
	mem := maintenance.NewMemory()
	mode := &countingMode{Mode: mem}
	m := PreventRequestsDuringMaintenance(mode, MaintenanceOptions{CacheTTL: time.Hour})
	for range 3 {
		if res := run(t, m, ok, req("GET", "/")); res.Code != 200 {
			t.Fatalf("inactive: %d", res.Code)
		}
	}
	if mode.calls != 1 {
		t.Errorf("Active called %d times, want 1 (cached)", mode.calls)
	}
	if err := mem.Activate(context.Background(), maintenance.Payload{}); err != nil {
		t.Fatal(err)
	}
	if res := run(t, m, ok, req("GET", "/")); res.Code != 200 {
		t.Errorf("within the cache window the old state applies, got %d", res.Code)
	}

	uncached := &countingMode{Mode: mem}
	m2 := PreventRequestsDuringMaintenance(uncached, MaintenanceOptions{CacheTTL: -1})
	for range 2 {
		if res := run(t, m2, ok, req("GET", "/")); res.Code != 503 {
			t.Errorf("uncached active: %d", res.Code)
		}
	}
	if uncached.calls != 2 {
		t.Errorf("uncached Active called %d times, want 2", uncached.calls)
	}
}
