package testing

import (
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

func sessionRoutes(r *routing.Router) {
	r.Get("/s/show", func(c *http.Ctx) error {
		v, _ := c.Session().Get("seeded")
		return c.JSON(200, map[string]any{"seeded": v})
	}).Middleware("web")
	r.Get("/s/put", func(c *http.Ctx) error {
		c.Session().Put("status", "saved")
		c.Session().Put("count", 2)
		c.Session().Put("user", map[string]any{"name": "Taylor"})
		return c.String(200, "ok")
	}).Middleware("web")
	r.Post("/s/invalid", func(c *http.Ctx) error {
		return routing.Redirect(c).Back().
			WithInput(map[string]any{"name": "Taylor", "email": "bad"}).
			WithErrors(map[string][]string{"email": {"The email must be valid."}, "name": {"Too short."}}).
			WithErrors(map[string][]string{"title": {"Required."}}, "posts").
			Send()
	}).Middleware("web")
	r.Post("/s/ok", func(c *http.Ctx) error { return routing.Redirect(c).Back().Send() }).Middleware("web")
	r.Get("/s/none", func(c *http.Ctx) error { return c.String(200, "no session") })
	r.Post("/s/json", func(c *http.Ctx) error {
		return c.JSON(422, map[string]any{"message": "x", "errors": map[string]any{"name": []string{"Required."}}})
	}).Middleware("web")
}

func sessionApp(t *stdtesting.T) *App {
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(sessionRoutes)
	}, Config("app.key", testKey))
}

// Source: InteractsWithSessionTest, TestResponseTest::testAssertSessionHas*.
func TestWithSessionAndSessionAssertions(t *stdtesting.T) {
	app := sessionApp(t)
	f := record(t)
	app.t = f

	f.expectPass(t, func() {
		app.WithSession(map[string]any{"seeded": "yes"}).Session(map[string]any{"other": 1}).
			Get("/s/show").AssertJSONPath("seeded", "yes").AssertSessionHas("seeded", "yes").AssertSessionHas("other")
	})
	// The seed was applied once; the session keeps it through the cookie.
	f.expectPass(t, func() { app.Get("/s/show").AssertJSONPath("seeded", "yes") })
	if app.SessionData()["seeded"] != "yes" {
		t.Errorf("SessionData = %v", app.SessionData())
	}

	r := app.Get("/s/put")
	f.expectPass(t, func() {
		r.AssertSessionHas("status").AssertSessionHas("status", "saved").AssertSessionHas("user.name", "Taylor").
			AssertSessionHas("count", func(v any) bool { return v == 2 }).
			AssertSessionHasAll(map[string]any{"status": "saved", "count": 2, "seeded": nil}).
			AssertSessionHasKeys("status", "count").
			AssertSessionMissing("nope").AssertSessionMissing("status", "other").
			AssertSessionMissing("count", func(v any) bool { return v == 3 }).
			AssertSessionMissingKeys("a", "b")
	})
	f.expectFail(t, "Session is missing expected key [nope].", func() { r.AssertSessionHas("nope") })
	f.expectFail(t, `[status] "saved" equals "x"`, func() { r.AssertSessionHas("status", "x") })
	f.expectFail(t, "passes the check", func() { r.AssertSessionHas("count", func(any) bool { return false }) })
	f.expectFail(t, "Session has unexpected key [status].", func() { r.AssertSessionMissing("status") })
	f.expectFail(t, "is not equal to", func() { r.AssertSessionMissing("status", "saved") })
	f.expectFail(t, "fails the check", func() { r.AssertSessionMissing("count", func(any) bool { return true }) })
	if r.SessionData()["status"] != "saved" {
		t.Errorf("Response.SessionData = %v", r.SessionData())
	}

	app.FlushSession()
	f.expectPass(t, func() { app.Get("/s/show").AssertJSONPath("seeded", nil).AssertSessionMissing("seeded") })

	none := app.Get("/s/none")
	if none.SessionData() != nil {
		t.Errorf("a request without a session has session data")
	}
	f.expectFail(t, "missing expected key", func() { none.AssertSessionHas("x") })
}

// Source: TestResponseTest::testAssertSessionHasErrors and friends,
// testAssertSessionHasInput, testAssertSessionMissingInput,
// testAssertSessionValidationErrorsUsingAssertInvalid/Valid,
// testAssertSessionOnlyValidationErrorsUsingAssertOnlyInvalid.
func TestSessionErrorAssertions(t *stdtesting.T) {
	app := sessionApp(t)
	f := record(t)
	app.t = f

	r := app.From("/form").Post("/s/invalid", nil)
	f.expectPass(t, func() {
		r.AssertRedirectBackWithErrors([]string{"email", "name"}).
			AssertSessionHasErrors("email").
			AssertSessionHasErrors(map[string]string{"email": "The email must be valid."}).
			AssertSessionHasErrorsIn("posts", []string{"title"}).
			AssertSessionDoesntHaveErrors([]string{"password"}).
			AssertSessionDoesntHaveErrors(map[string]string{"email": "other"}).
			AssertSessionHasInput("name").AssertSessionHasInput("name", "Taylor").
			AssertSessionHasInput("email", func(v any) bool { return v == "bad" }).
			AssertSessionMissingInput("password").
			AssertInvalid([]string{"email"}).
			AssertInvalid(map[string]string{"email": "must be valid"}).
			AssertInvalid("title", "posts").
			AssertOnlyInvalid([]string{"email", "name"}).
			AssertValid([]string{"password"}).
			AssertValid(nil, "other")
	})
	f.expectFail(t, "Session missing error: password", func() { r.AssertSessionHasErrors("password") })
	f.expectFail(t, `contains "nope"`, func() { r.AssertSessionHasErrors(map[string]string{"email": "nope"}) })
	f.expectFail(t, "Session has unexpected error: email", func() { r.AssertSessionDoesntHaveErrors("email") })
	f.expectFail(t, "does not contain", func() { r.AssertSessionDoesntHaveErrors(map[string]string{"name": "Too short."}) })
	f.expectFail(t, "Session has unexpected errors:", func() { r.AssertSessionHasNoErrors() })
	f.expectFail(t, "Session has unexpected errors:", func() { r.AssertSessionDoesntHaveErrors(nil) })
	f.expectFail(t, "Session is missing expected key [password].", func() { r.AssertSessionHasInput("password") })
	f.expectFail(t, `[name] "Taylor" equals "x"`, func() { r.AssertSessionHasInput("name", "x") })
	f.expectFail(t, "passes the check", func() { r.AssertSessionHasInput("name", func(any) bool { return false }) })
	f.expectFail(t, "Session has unexpected key [name].", func() { r.AssertSessionMissingInput("name") })
	f.expectFail(t, "Failed to find a validation error in session for key: 'password'", func() { r.AssertInvalid("password") })
	f.expectFail(t, "'email' => 'nope'", func() { r.AssertInvalid(map[string]string{"email": "nope"}) })
	f.expectFail(t, "Response has unexpected validation errors: 'name'", func() { r.AssertOnlyInvalid("email") })
	f.expectFail(t, "Found unexpected validation error for key: 'email'", func() { r.AssertValid("email") })
	f.expectFail(t, "Response has unexpected validation errors:", func() { r.AssertValid(nil) })
	f.expectFail(t, "does not have validation errors", func() { r.AssertInvalid("x", "empty-bag") })
	f.expectFail(t, "Session missing error: x", func() { r.AssertRedirectBackWithErrors("x") })

	ok := app.From("/form").Post("/s/ok", nil)
	f.expectPass(t, func() {
		ok.AssertRedirectBackWithoutErrors().AssertSessionHasNoErrors().AssertSessionDoesntHaveErrors("email").AssertValid(nil)
	})
	f.expectFail(t, "Session is missing expected key [errors].", func() { ok.AssertInvalid("email") })
	f.expectFail(t, "Session is missing expected key [errors].", func() { ok.AssertOnlyInvalid("email") })

	// JSON responses read the body, not the session.
	j := app.PostJSON("/s/json", nil)
	f.expectPass(t, func() { j.AssertInvalid("name").AssertOnlyInvalid("name").AssertValid("email") })
	f.expectFail(t, "unexpected validation error", func() { j.AssertValid(nil) })
}
