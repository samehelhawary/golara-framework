# HTTP tests

```go ignore
func TestCreatePost(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	user := &models.User{Name: "Ann", Email: "ann@example.com"}
	if err := strata.Save(app.Context(), user); err != nil {
		t.Fatal(err)
	}

	app.ActingAs(authprovider.Wrap(user)).
		Post("/posts", map[string]any{"title": "Hello", "body": "World"}).
		AssertRedirect("/posts").
		AssertSessionHasNoErrors()

	app.AssertDatabaseHas("posts", map[string]any{"title": "Hello"})

	app.PostJSON("/api/posts", map[string]any{}).
		AssertUnprocessable().
		AssertJSONValidationErrors("title")
}
```

Requests: `Get`, `Post`, `Put`, `Patch`, `Delete`, and their `JSON` forms (`GetJSON`, `PostJSON`, ...), with `WithHeader`, `WithToken`, `WithSession`, `WithCookie`, `ActingAs` and `FollowingRedirects`. CSRF checks are skipped in tests.

Response assertions include `AssertOk`, `AssertStatus`, `AssertCreated`, `AssertNotFound`, `AssertForbidden`, `AssertRedirect`, `AssertSee`, `AssertDontSee`, `AssertJSON`, `AssertJSONPath`, `AssertJSONCount`, `AssertJSONStructure`, `AssertExactJSON`, `AssertValid`, `AssertInvalid`, `AssertSessionHas`, `AssertSessionHasErrors`, `AssertViewIs`, `AssertViewHas`, `AssertCookie` and `AssertHeader`. Database assertions: `AssertDatabaseHas`, `AssertDatabaseMissing`, `AssertDatabaseCount`, and `gtest.AssertModelExists`. Authentication: `AssertAuthenticated`, `AssertGuest`.

## Calling a handler directly

A unit test can call a handler, or a helper that takes a `*http.Ctx`, without booting the application. `htest.NewCtx` (package `http/httptest`) builds the `Ctx` and releases it when the test ends; `htest.WithParam` and `htest.WithSession` add a route parameter and a session:

```go
show := func(c *http.Ctx) error { return c.String(200, "post "+c.Param("post")) }

w := httptest.NewRecorder()
c := htest.NewCtx(t, w, htest.NewRequest("GET", "/posts/7", nil), htest.WithParam("post", "7"))
if err := show(c); err != nil || w.Body.String() != "post 7" {
	t.Errorf("show: %v %q", err, w.Body.String())
}
```
