package testing

import (
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type pinged struct{}

// A request carries its application's events dispatcher, so events.Dispatch
// in a handler reaches that application even when another one booted
// after it and became the default (tests that run in parallel).
func TestRequestsDispatchToTheirOwnApp(t *stdtesting.T) {
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
			WithRouting(func(r *routing.Router) {
				r.Get("/ping", func(c *http.Ctx) error {
					if err := events.Dispatch(c, pinged{}); err != nil {
						return err
					}
					return c.String(200, "ok")
				})
			})
	}
	first := NewApp(t, build, Config("app.key", testKey))
	fake := FakeEvents(first)
	NewApp(t, build, Config("app.key", testKey)) // now the default application

	first.Get("/ping").AssertOk()
	events.AssertDispatchedTimes[pinged](t, fake, 1)
	if err := events.Dispatch(first.Context(), pinged{}); err != nil {
		t.Fatal(err)
	}
	events.AssertDispatchedTimes[pinged](t, fake, 2)
}
