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
