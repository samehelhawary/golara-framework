package foundation

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func tokyoApp(t *testing.T, clock chrono.Clock, fn func(r *routing.Router)) *App {
	t.Helper()
	return mustCreate(t, newBuilder(t).
		WithClock(clock).
		WithConfig(func(r *config.Repository) error { return r.Set("app.timezone", "Asia/Tokyo") }).
		WithRouting(fn))
}

func TestRequestContextCarriesTheAppClock(t *testing.T) {
	fixed := time.Date(2026, 3, 4, 23, 30, 0, 0, time.UTC)
	var got time.Time
	app := tokyoApp(t, chrono.NewFake(fixed), func(r *routing.Router) {
		r.Get("/now", func(c *http.Ctx) error {
			got = chrono.Now(c)
			return c.String(200, "ok")
		})
	})
	if w := do(app, "GET", "/now"); w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	if got.Location().String() != "Asia/Tokyo" {
		t.Errorf("chrono.Now(c) location = %v, want Asia/Tokyo", got.Location())
	}
	if !got.Equal(fixed) {
		t.Errorf("chrono.Now(c) = %v, want the app clock's %v", got, fixed)
	}
	if got.Day() != 5 {
		t.Errorf("day in app.timezone = %d, want 5", got.Day())
	}
}

func TestRequestContextKeepsAClockSetOutside(t *testing.T) {
	outer := chrono.NewFake(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	var got time.Time
	app := tokyoApp(t, chrono.NewFake(time.Now()), func(r *routing.Router) {
		r.Get("/now", func(c *http.Ctx) error {
			got = chrono.Now(c)
			return c.String(200, "ok")
		})
	})
	req := httptest.NewRequest("GET", "/now", nil)
	req = req.WithContext(chrono.WithClock(req.Context(), outer))
	app.Handler().ServeHTTP(httptest.NewRecorder(), req)
	if !got.Equal(outer.Now()) {
		t.Errorf("chrono.Now(c) = %v, want the outer clock's %v", got, outer.Now())
	}
}

func TestWithAppCarriesTheAppClock(t *testing.T) {
	fixed := time.Date(2026, 3, 4, 23, 30, 0, 0, time.UTC)
	app := tokyoApp(t, chrono.NewFake(fixed), func(*routing.Router) {})
	now := chrono.Now(WithApp(context.Background(), app))
	if now.Location().String() != "Asia/Tokyo" || !now.Equal(fixed) {
		t.Errorf("chrono.Now(WithApp(ctx)) = %v, want %v in Asia/Tokyo", now, fixed)
	}
}
