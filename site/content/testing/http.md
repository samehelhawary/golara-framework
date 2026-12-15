# HTTP tests

The test application sends requests to the application's HTTP handler in-process: nothing listens on a port. Each request returns a `*gtest.Response` whose assertions chain.

```go
func TestCreatePost(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	user := &User{Name: "Ann", Email: "ann@example.com"}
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

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }

type User struct {
	strata.IDModel
	Name  string
	Email string
}
-->

## Making requests

Requests: `Get`, `Post`, `Put`, `Patch`, `Delete`, and their `JSON` forms (`GetJSON`, `PostJSON`, ...), with `WithHeader`, `WithToken`, `WithSession`, `WithCookie`, `ActingAs` and `FollowingRedirects`. CSRF checks are skipped in tests.

| Method | Sends |
|---|---|
| `Get(uri, headers...)`, `Head(uri, headers...)` | A request without a body |
| `Post(uri, data, headers...)`, `Put`, `Patch`, `Delete`, `Options` | `data` as a form |
| `GetJSON(uri, headers...)` | A request that accepts JSON |
| `PostJSON(uri, data, headers...)`, `PutJSON`, `PatchJSON`, `DeleteJSON`, `OptionsJSON` | `data` encoded as JSON, with `Content-Type` and `Accept` set to `application/json` |
| `Call(method, uri, data, headers)` | Any method, with form data; `data` becomes the query string for `GET` and `HEAD` |
| `JSON(method, uri, data, headers)` | Any method, with a JSON body |

The optional `headers` arguments are `map[string]string` values sent with that one request. A relative `uri` is resolved against the configured `app.url`.

Form data is a `url.Values`, a `map[string]string`, or a `map[string]any` whose nested maps and slices become bracket keys (`user[name]`, `tags[]`). Any other value, such as a struct, is converted through its JSON encoding. A `nil` form value is sent as an empty string and a `bool` as `1` or `0`. For the JSON methods, `data` is any value `encoding/json` can encode; a `[]byte` or `json.RawMessage` is sent as it is.

```go
app := gtest.NewApp(t, bootstrap.App)

app.Get("/posts?page=2").AssertOk()
app.Post("/posts", map[string]any{
	"title": "Hello",
	"tags":  []string{"go", "web"},
	"meta":  map[string]any{"draft": true},
}).AssertRedirect()
app.PutJSON("/api/posts/1", map[string]any{"title": "Changed"}).AssertOk()
app.Delete("/posts/1", nil).AssertRedirect("/posts")
app.GetJSON("/api/posts", map[string]string{"X-Version": "2"}).AssertOk()
```

### Headers

These methods return the application, so they chain into a request. What they set stays for every later request of the test.

| Method | Effect |
|---|---|
| `WithHeader(name, value)`, `WithHeaders(map)` | Send headers with every later request |
| `WithoutHeader(name)`, `WithoutHeaders(names...)`, `FlushHeaders()` | Stop sending them |
| `WithToken(token, type...)` | Send `Authorization: Bearer <token>`, or another type |
| `WithBasicAuth(user, password)` | Send HTTP basic credentials |
| `WithoutToken()` | Stop sending the `Authorization` header |
| `From(uri)` | Send `uri` as the `Referer`, so a redirect back returns to it |
| `WithServerVariables(map)` | Set `REMOTE_ADDR`, `HTTP_HOST` (or `SERVER_NAME`), `HTTPS` (`on` or `1`), and `HTTP_*` headers |
| `WithContext(func(ctx) ctx)` | Decorate the context of every later request |
| `BeforeEachRequest(func(r *stdhttp.Request))` | Change each request before the application handles it (`stdhttp` is the standard library's `net/http`) |

### Cookies

The client keeps the cookies the application sets and sends them back, so a session carries over between the requests of one test.

| Method | Effect |
|---|---|
| `WithCookie(name, value)`, `WithCookies(map)` | Send a cookie, encrypted for the cookie encryption middleware when the application has a key |
| `WithUnencryptedCookie(name, value)`, `WithUnencryptedCookies(map)` | Send a cookie as plain text |
| `WithoutCookieEncryption()`, `WithCookieEncryption()` | Send the `WithCookie` cookies as plain text, and back |
| `WithCredentials()` | Make the JSON requests send cookies too. Form requests always send them |
| `Cookie(name)` | The value of a cookie the application set, as the client would send it back |
| `FlushCookies()` | Forget every cookie, as a new browser would |

JSON requests do not send cookies unless `WithCredentials()` was called, as in the source framework. Call it before testing a JSON endpoint that reads the session.

### File uploads

A form whose `map[string]any` holds a `*gtest.File` (or a `[]*gtest.File`) is sent as `multipart/form-data`:

```go
app := gtest.NewApp(t, bootstrap.App)
disk := gtest.FakeStorage(app, "public")

app.Post("/avatar", map[string]any{
	"name":   "Ann",
	"avatar": gtest.FakeFile("avatar.png", []byte("\x89PNG\r\n\x1a\n"), "image/png"),
}).AssertRedirect()

disk.AssertExists(t, "avatars/avatar.png")
```

| Function | Returns |
|---|---|
| `gtest.FakeFile(name, content, contentType...)` | An upload with the given content; the content type is guessed from the content when omitted |
| `gtest.FakeFileSized(name, kilobytes, contentType...)` | An upload of that many kilobytes of zero bytes |
| `gtest.FileFromPath(t, path, name...)` | An upload with the content of a file on disk |

## Acting as a user

`ActingAs(user, guard...)` authenticates the later requests as `user` on the guard, which also becomes their default guard. `user` is an `auth.Authenticatable`: a model that implements it, or `authprovider.Wrap(model)`. `Be` is an alias.

```go
app := gtest.NewApp(t, bootstrap.App)
admin := authprovider.Wrap(&User{Name: "Ann"})

app.ActingAs(admin).Get("/dashboard").AssertOk()
app.AssertAuthenticatedAs(admin)

app.Post("/logout", nil).AssertRedirect("/")
app.AssertGuest()
```

The user is not written to the session; each request sets it on its guard. A request that logs the user out, or logs another one in, changes who the later requests are authenticated as.

| Assertion on the application | Passes when |
|---|---|
| `AssertAuthenticated(guard...)` | A user is authenticated: by `ActingAs`, or by the session or "remember me" cookie the client holds after signing in through the application |
| `AssertGuest(guard...)` | Nobody is |
| `AssertAuthenticatedAs(user, guard...)` | The authenticated user has the same type and identifier as `user` |
| `AssertCredentials(credentials, guard...)` | The credentials are valid for the guard's user provider |
| `AssertInvalidCredentials(credentials, guard...)` | They are not |

`app.IsAuthenticated(guard...)` returns the same answer as a `bool`.

## Session and CSRF

The CSRF check is skipped in the `testing` environment, so a form post needs no token. To test the check itself, boot the application in another environment with `gtest.Environment(...)`.

`WithSession(data)` puts values in the session before the next request; calls merge. `FlushSession()` empties it. `app.SessionData()` returns the session as it was saved after the last request that started one, and `Response.SessionData()` the same for one response.

```go
app := gtest.NewApp(t, bootstrap.App)

app.WithSession(map[string]any{"cart": []any{1, 2}}).
	Get("/cart").
	AssertOk().
	AssertSessionHas("cart")

app.From("/posts/create").
	Post("/posts", map[string]any{"title": ""}).
	AssertRedirectBackWithErrors("title").
	AssertSessionHasInput("title")
```

Session values are compared in their stored (JSON) form: a number reads back as a number whatever its Go type was, and a struct as a map.

## Middleware and errors

| Method | Effect |
|---|---|
| `WithoutMiddleware(names...)` | Later requests skip every middleware, global and route, or only the named ones. A name is an alias (`auth`, or `throttle` for `throttle:60,1`), a group (`web` skips its members) or the Go name of a middleware function |
| `WithMiddleware(names...)` | Undo it: with no names it clears the skip-everything switch only, otherwise it re-enables the named middleware |
| `WithoutExceptionHandling(except...)` | An error a request ends with fails the test, with its causal chain and, for a panic, its stack. The response is still rendered and returned. Errors that match an `except` matcher (`errors.Matches[E]()`) are handled as usual |
| `WithExceptionHandling()` | Undo it |

```go
app := gtest.NewApp(t, bootstrap.App)

app.WithoutMiddleware("auth", "throttle").Get("/admin").AssertOk()
app.WithoutExceptionHandling().Get("/reports/1").AssertOk()
```

`Response.Err()` returns the error a request ended with, or `nil`, whether or not exception handling is on.

## Following redirects

`FollowingRedirects()` makes the later requests follow redirects, up to ten; the returned response is the last one of the chain, and `Redirects()` returns the ones before it, oldest first. A 307 or 308 repeats the method and body; any other redirect is followed with `GET`.

```go
app := gtest.NewApp(t, bootstrap.App)

res := app.FollowingRedirects().Post("/login", map[string]any{
	"email":    "ann@example.com",
	"password": "password",
})
res.AssertOk().AssertSee("Dashboard")
first := res.Redirects()[0].Status() // 302
```

## Response assertions

Every assertion returns the response. `uri` arguments may be relative; they are compared as absolute URLs.

### Status

| Assertion | Status |
|---|---|
| `AssertStatus(code)` | The given code |
| `AssertSuccessful()`, `AssertRedirection()`, `AssertClientError()`, `AssertServerError()` | 2xx, 3xx, 4xx, 5xx |
| `AssertOk()`, `AssertCreated()`, `AssertAccepted()` | 200, 201, 202 |
| `AssertNoContent(status...)` | 204 (or the given status) and an empty body |
| `AssertMovedPermanently()`, `AssertFound()`, `AssertNotModified()`, `AssertTemporaryRedirect()`, `AssertPermanentRedirect()` | 301, 302, 304, 307, 308 |
| `AssertBadRequest()`, `AssertUnauthorized()`, `AssertPaymentRequired()`, `AssertForbidden()`, `AssertNotFound()` | 400, 401, 402, 403, 404 |
| `AssertMethodNotAllowed()`, `AssertNotAcceptable()`, `AssertRequestTimeout()`, `AssertConflict()`, `AssertGone()` | 405, 406, 408, 409, 410 |
| `AssertUnsupportedMediaType()`, `AssertUnprocessable()`, `AssertFailedDependency()`, `AssertTooManyRequests()` | 415, 422, 424, 429 |
| `AssertInternalServerError()`, `AssertServiceUnavailable()` | 500, 503 |

### Redirects

| Assertion | Passes when |
|---|---|
| `AssertRedirect(uri...)` | The response is a redirect (201, 301, 302, 303, 307 or 308), to `uri` when given |
| `AssertRedirectContains(s)` | It is a redirect whose location contains `s` |
| `AssertRedirectToRoute(name, params...)` | It redirects to the named route |
| `AssertRedirectToSignedRoute(name, params...)` | It redirects to a valid signed URL of the named route, or to any valid signed URL when `name` is empty |
| `AssertRedirectBack()` | It redirects to the previous URL: the `Referer` sent with `From`, or `/` |
| `AssertRedirectBackWithErrors(keys, bag...)` | It redirects back with validation errors for `keys` in the session |
| `AssertRedirectBackWithoutErrors()` | It redirects back with no validation errors |
| `AssertLocation(uri)` | The `Location` header matches `uri`, whatever the status |

### Headers and cookies

| Assertion | Passes when |
|---|---|
| `AssertHeader(name, value...)` | The header is present, with `value` when given |
| `AssertHeaderContains(name, s)` | The header contains `s` |
| `AssertHeaderMissing(name)` | The header is absent |
| `AssertCookie(name, value...)` | The response set the cookie, with `value` (after decryption) when given |
| `AssertPlainCookie(name, value...)` | The response set an unencrypted cookie |
| `AssertCookieExpired(name)`, `AssertCookieNotExpired(name)` | The response set the cookie expired, or not |
| `AssertCookieMissing(name)` | The response did not set the cookie |
| `AssertDownload(filename...)` | The response is an attachment, named `filename` when given |

### Body

| Assertion | Passes when |
|---|---|
| `AssertContent(s)` | The body equals `s` |
| `AssertSee(values...)`, `AssertDontSee(values...)` | The body contains each value, or none, after the value is HTML-escaped |
| `AssertSeeHTML(values...)`, `AssertDontSeeHTML(values...)` | The body contains each value as it is, or none |
| `AssertSeeText(values...)`, `AssertDontSeeText(values...)` | The body with its tags stripped contains each value, or none |
| `AssertSeeInOrder(values...)`, `AssertSeeHTMLInOrder(values...)`, `AssertSeeTextInOrder(values...)` | The values appear in the given order |
| `AssertStreamed()`, `AssertNotStreamed()` | The response was streamed (flushed), or not |
| `AssertStreamedContent(s)`, `AssertStreamedJSONContent(v)` | The streamed body equals `s`, or is JSON equal to `v` |
| `AssertSuccessfulPrecognition()` | The response is a successful precognitive one: 204 with the `Precognition-Success` header |

### JSON

Expected values are ordinary Go values (maps, slices, structs). They are compared after encoding to JSON, so `map[string]any{"id": 1}` matches `{"id":1}`. A path is a dot path: numeric segments index arrays, and `*` matches every element.

| Assertion | Passes when |
|---|---|
| `AssertJSON(expected, strict...)` | The body contains `expected` as a subset. Values compare loosely (`"1"` equals `1`) unless `strict` is `true`. With a `func(j *gtest.JSON)`, runs the fluent assertions below |
| `AssertExactJSON(expected)` | The body equals `expected`; only the order of object keys may differ |
| `AssertSimilarJSON(expected)` | The body equals `expected`, ignoring the order of list items too |
| `AssertJSONFragment(fragment)`, `AssertJSONFragments(fragments...)` | Every entry of the fragment appears somewhere in the body |
| `AssertJSONMissing(fragment)` | No entry of the fragment appears in the body |
| `AssertJSONMissingExact(fragment)` | The body does not contain the whole fragment |
| `AssertJSONPath(path, expected)`, `AssertJSONPaths(map)` | The value at `path` equals `expected`, or satisfies it when it is a `func(v any) bool` |
| `AssertJSONPathCanonicalizing(path, expected)`, `AssertJSONPathsCanonicalizing(map)` | The array at `path` holds the expected values in any order |
| `AssertJSONMissingPath(path)`, `AssertJSONMissingPaths(paths...)` | Nothing exists at `path` |
| `AssertJSONCount(count, key...)` | The body, or the value at `key`, has `count` items |
| `AssertJSONIsArray(key...)`, `AssertJSONIsObject(key...)` | The body, or the value at `key`, is a list, or an object |
| `AssertJSONStructure(structure...)` | The body has the keys of the structure; with no structure, that it is valid JSON |
| `AssertExactJSONStructure(structure...)` | The same, and no level has other keys |

A structure is a `[]any` of keys. A `map[string]any` entry describes the keys below a key, and `"*"` every item of a list:

```go
app := gtest.NewApp(t, bootstrap.App)

app.GetJSON("/api/posts").
	AssertOk().
	AssertJSONCount(2, "data").
	AssertJSONPath("data.0.title", "Hello").
	AssertJSONPath("meta.total", func(v any) bool { return v != nil }).
	AssertJSONFragment(map[string]any{"title": "Hello"}).
	AssertJSONStructure([]any{
		"meta",
		map[string]any{"data": map[string]any{"*": []any{"id", "title"}}},
	})
```

`Response.JSON(path...)` returns the decoded body, or the value at a path, and `DecodeJSON(&v)` decodes the body into a value of your own type.

### Fluent JSON

`AssertJSON` with a function receives a `*gtest.JSON` scoped to the document. A scope fails when the test did not touch every one of its properties, unless it calls `Etc()`; this catches a response that leaks a field.

```go
app := gtest.NewApp(t, bootstrap.App)

app.GetJSON("/api/posts/1").AssertJSON(func(j *gtest.JSON) {
	j.Where("data.title", "Hello").
		WhereType("data.id", "integer").
		Has("data.tags", 2).
		Has("data.author", func(a *gtest.JSON) {
			a.Where("name", "Ann").Missing("password").Etc()
		}).
		Etc()
})
```

| Method | Asserts |
|---|---|
| `Has(key, args...)` | The property exists. With an `int`, that it has that many elements; with a `func(*gtest.JSON)`, scopes into it; with both (or `nil` and a function), scopes into its first element |
| `HasAll(keys...)`, `HasAny(keys...)`, `HasAllCounts(map)` | All, or one, of the keys exist; each key has the given count |
| `Missing(key)`, `MissingAll(keys...)` | The property does not exist |
| `Where(key, expected)`, `WhereAll(map)` | The property equals `expected`, or a `func(any) bool` accepts it |
| `WhereNot(key, expected)` | The property exists and differs |
| `WhereNull(key)`, `WhereNotNull(key)` | The property exists and is null, or is not |
| `WhereType(key, types...)`, `WhereAllType(map)` | The property has one of the types `string`, `integer`, `double`, `boolean`, `array` or `null`; a union is written `"string\|null"` |
| `WhereContains(key, expected)` | The property contains the value, or every value of a `[]any` |
| `Count(n)`, `CountBetween(lo, hi)`, `CountOf(key, n)` | The scope, or the property, has that many elements |
| `First(fn)`, `Each(fn)` | Scopes into the first element, or every element in turn |
| `Etc()` | Allows properties the test does not assert on |
| `Dump(key...)` | Writes the scope, or a property, to standard error |

`gtest.AssertJSONFluent(t, body, fn)` runs the same assertions on any JSON bytes, and `gtest.NewJSONString(body)` gives the path, fragment and structure assertions outside a response.

### Validation errors

| Assertion | Passes when |
|---|---|
| `AssertValid(keys, bag...)` | There are no validation errors for `keys`, or none at all when `keys` is `nil` |
| `AssertInvalid(errs, bag...)` | There are validation errors for the keys |
| `AssertOnlyInvalid(errs, bag...)` | The same, and no other key has errors |
| `AssertJSONValidationErrors(errs, responseKey...)` | The JSON body has errors for the keys, under `errors` unless `responseKey` is given |
| `AssertOnlyJSONValidationErrors(errs, responseKey...)` | The same, and no other key has errors |
| `AssertJSONValidationErrorFor(key, responseKey...)` | The JSON body has an error for `key` |
| `AssertJSONMissingValidationErrors(keys, responseKey...)` | The JSON body has no errors for the keys, or none at all with `nil` |

`AssertValid`, `AssertInvalid` and `AssertOnlyInvalid` look in the JSON body for a JSON response and in the session's error bag otherwise. The keys are a `string`, a `[]string`, or a map of key to the message (or messages) the key must have:

```go
app := gtest.NewApp(t, bootstrap.App)

app.Post("/posts", map[string]any{"title": ""}).
	AssertInvalid(map[string]any{"title": "required"}).
	AssertValid("body")

app.PostJSON("/api/posts", map[string]any{"title": ""}).
	AssertUnprocessable().
	AssertOnlyJSONValidationErrors([]string{"title"})
```

### Session

| Assertion | Passes when |
|---|---|
| `AssertSessionHas(key, value...)` | The session has `key`, equal to `value` or satisfying a `func(v any) bool` when given |
| `AssertSessionHasAll(map)` | The session has each key with its value; a `nil` value only checks the key |
| `AssertSessionHasKeys(keys...)`, `AssertSessionMissingKeys(keys...)` | The session has every key, or none |
| `AssertSessionMissing(key, value...)` | The session does not have `key`, or its value differs from `value` |
| `AssertSessionHasInput(key, value...)`, `AssertSessionMissingInput(keys...)` | The flashed old input has `key`, or none of the keys |
| `AssertSessionHasErrors(keys, bag...)`, `AssertSessionHasErrorsIn(bag, keys)` | The session has validation errors for the keys, in the `default` bag or the named one |
| `AssertSessionDoesntHaveErrors(keys, bag...)` | The session has no errors for the keys |
| `AssertSessionHasNoErrors()` | The session has no validation errors |

### Views

| Assertion | Passes when |
|---|---|
| `AssertViewIs(name)` | The request rendered the named view |
| `AssertViewHas(key, value...)` | The view data has `key`, equal to `value` or satisfying a `func(v any) bool` when given |
| `AssertViewHasAll(map)` | The view data has each key and value |
| `AssertViewMissing(key)` | The view data does not have `key` |

`Views()` returns the names of the views the request rendered, in order, and `ViewData(key...)` the data passed to the rendered view, or one value of it.

```go
app := gtest.NewApp(t, bootstrap.App)

app.Get("/posts").
	AssertViewIs("posts.index").
	AssertViewHas("title", "Posts").
	AssertViewHas("posts", func(v any) bool { return v != nil })
```

### Bridge pages

| Assertion | Passes when |
|---|---|
| `AssertBridge(component, props...)` | The response is a [Bridge](../basics/bridge.md) page of `component`, with the given props (dotted paths, compared as JSON) |
| `AssertBridgeMissing(keys...)` | The Bridge page has none of the props |

`BridgePage()` returns the page: the JSON of a Bridge visit, or the page the root view printed on a first visit.

## Reading and debugging a response

| Method | Returns |
|---|---|
| `Status()`, `Header()`, `Body()`, `Content()` | The status code, headers, and body as bytes or a string |
| `Cookies()`, `CookieValue(name, decrypt)` | The cookies the response set; one value, decrypted when asked |
| `Request()` | The request the response answers |
| `Err()` | The error the request ended with |
| `Dump()` | Logs the status, headers and body through `t.Logf`, and returns the response |
| `DumpHeaders()` | Logs the headers |

`Dump` writes to the test log, which `go test` shows for a failed test, or for every test with `-v`:

```go
app := gtest.NewApp(t, bootstrap.App)

app.Get("/posts").Dump().AssertOk()
```

A failed status assertion already prints why the request failed: the error it ended with, the validation errors in the session, or the start of the error response's body.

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

`htest.Call(t, handler, request)` runs one handler and records the response; `htest.Serve` does the same for a standard `net/http` handler, such as a router. The recorded response has a small set of assertions, named and called as on the `gtest` response: `AssertStatus`, `AssertOk`, `AssertSee`, `AssertDontSee`, `AssertHeader(key, value)` and `AssertJSONPath(path, want)`, where `want` is a value or a `func(v any) bool`. Its older names `AssertOK` and `AssertJSON(path, want)` still work; use `AssertJSONPath`, because `AssertJSON` on the `gtest` response matches a whole document instead.

```go
ping := func(c *http.Ctx) error { return c.JSON(200, map[string]any{"pong": true}) }

htest.Call(t, ping, htest.JSONRequest("POST", "/ping", map[string]any{"n": 1})).
	AssertOk().
	AssertJSONPath("pong", true)
```

| Function | Builds |
|---|---|
| `htest.NewRequest(method, target, body)` | A request; `body` is `nil`, a `string`, a `[]byte` or an `io.Reader` |
| `htest.JSONRequest(method, target, v)` | A request with `v` as its JSON body |
| `htest.FormRequest(method, target, form)` | A URL-encoded form request |
| `htest.MultipartRequest(method, target, fields, files)` | A multipart request with fields and uploaded files |
| `htest.CreateFile(name, kilobytes, mimeType...)`, `htest.CreateFileWithContent(name, content)` | A fake `*http.UploadedFile` |
| `htest.Image(name, size...)` | A fake PNG, JPEG or GIF upload of the given width and height (10 by 10 by default) |

## Related

- [Getting started](getting-started.md): the test application and its options.
- [Database](database.md): `AssertDatabaseHas` and the other database assertions.
- [Mocking](mocking.md): fakes for mail, events, storage and the rest.
- [Validation](../basics/validation.md), [Sessions](../basics/sessions.md), [CSRF protection](../basics/csrf.md) and [Authentication](../security/authentication.md).

Package reference: [testing](https://pkg.go.dev/github.com/samehelhawary/golara-framework/testing), [http/httptest](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/httptest).
