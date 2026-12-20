package testing

import (
	stdtesting "testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func TestRequestsAndContextReadTheAppClock(t *stdtesting.T) {
	var got time.Time
	app := NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).
			WithEnvLookup(noEnv).
			WithConfig(func(r *config.Repository) error { return r.Set("app.timezone", "Asia/Tokyo") }).
			WithRouting(func(r *routing.Router) {
				r.Get("/now", func(c *http.Ctx) error {
					got = chrono.Now(c)
					return c.String(200, got.Format(time.RFC3339))
				})
			})
	})
	start := time.Date(2030, 1, 2, 23, 30, 0, 0, time.UTC)
	app.FreezeTime() // first, so no time passes after travelling
	app.TravelTo(start)

	app.Get("/now").AssertOk().AssertContent("2030-01-03T08:30:00+09:00")
	if got.Location().String() != "Asia/Tokyo" || !got.Equal(start) {
		t.Errorf("chrono.Now(c) in a request = %v, want %v in Asia/Tokyo", got, start)
	}

	now := chrono.Now(app.Context())
	if now.Location().String() != "Asia/Tokyo" || !now.Equal(start) {
		t.Errorf("chrono.Now(app.Context()) = %v, want %v in Asia/Tokyo", now, start)
	}
	if want := app.App.Clock().Now(); !now.Equal(want) || now.Location() != want.Location() {
		t.Errorf("chrono.Now(app.Context()) = %v, app clock = %v", now, want)
	}
}
