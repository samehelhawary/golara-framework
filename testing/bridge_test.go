package testing

import (
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/bridge"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

func TestAssertBridge(t *stdtesting.T) {
	app := NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(func(r *routing.Router) {
			r.Get("/page", func(c *http.Ctx) error {
				return bridge.Render(c, "Posts/Show", bridge.Props{"post": map[string]any{"id": 7, "tags": []string{"go"}}})
			})
			r.Get("/plain", func(c *http.Ctx) error { return c.JSON(200, map[string]any{"component": "x"}) })
		})
	}, Config("app.key", testKey))
	f := record(t)
	app.t = f
	h := map[string]string{bridge.HeaderBridge: "true", bridge.HeaderVersion: bridge.Default().Version(nil)}

	f.expectPass(t, func() {
		app.Get("/page", h).AssertBridge("Posts/Show", map[string]any{"post.id": 7.0, "post.tags": []any{"go"}}).
			AssertBridgeMissing("post.title")
	})
	f.expectFail(t, "is [Posts/Index] (it is [Posts/Show])", func() { app.Get("/page", h).AssertBridge("Posts/Index") })
	f.expectFail(t, "prop [post.id] is 8 (it is 7)", func() {
		app.Get("/page", h).AssertBridge("Posts/Show", map[string]any{"post.id": 8})
	})
	f.expectFail(t, "has no prop [post.title]", func() {
		app.Get("/page", h).AssertBridge("Posts/Show", map[string]any{"post.title": "x"})
	})
	f.expectFail(t, "has the prop [post.id]", func() { app.Get("/page", h).AssertBridgeMissing("post.id") })
	f.expectFail(t, "not a Bridge page", func() { app.Get("/plain").AssertBridge("x") })
}
