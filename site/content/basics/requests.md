# Requests and input

Every handler receives a `*http.Ctx`. It holds the request (`c.R`), the response writer (`c.W`), the matched route and its parameters, and the input, parsed on first use and cached for the rest of the request. It also implements `context.Context`, so pass it to anything that takes a context: queries, HTTP calls, cache reads.

## Request information

```go
path := c.Path()          // "/posts/1"
url := c.URL()            // "https://example.com/posts/1"
full := c.FullURL()       // with the query string
method := c.Method()      // "GET", or the _method override
if c.Is("admin/*") {      // the path matches a pattern
}
if c.RouteIs("admin.*") { // the route name matches
}
ip := c.IP()
agent := c.UserAgent()
token := c.BearerToken()
host := c.Host()
```

### Headers and content negotiation

```go
v := c.Header("X-Header-Name")
if c.ExpectsJSON() {      // an AJAX request that wants JSON, or Accept: application/json
}
if c.Accepts("text/html", "application/json") {
}
preferred := c.PrefersType("text/html", "application/json")
```

## Input

Input merges the query string and the body (JSON, URL-encoded form or multipart), and the body wins per top-level key, as in Laravel. Bracket-style names (`user[name]`, `tags[]`) become nested values. Dot notation reads nested values.

```go
all := c.All()
name := c.Input("name")                 // any; nil when missing
name2 := c.InputString("name", "Sally") // with a default
first := c.Input("products.0.name")
names := c.Input("products.*.name")
age := c.Integer("age")
price := c.Float("price")
subscribed := c.Boolean("subscribed")   // "1", "true", "on", "yes"
born, err := c.Date("birthday", "2006-01-02", time.UTC)
q := c.Query("q")                       // the query string only
only := c.Only("username", "password")
except := c.Except("credit_card")
```

`InputString` is Laravel's `$request->string()`; `JSONBody` is `$request->json()`. Those names changed because `c.String` and `c.JSON` write responses.

### Presence

```go
if c.Has("name") {                    // present, even if empty
}
if c.Filled("name") {                 // present and not empty
}
if c.Missing("name") {
}
if c.HasAny("name", "email") {
}
```

### Trimming and empty strings

The global `TrimStrings` and `ConvertEmptyStringsToNull` middleware trim input strings and turn empty ones into `nil`. Leave fields untrimmed with `m.TrimStrings("password", "password_confirmation")`.

### Binding into a struct

`http.BindJSON` decodes a JSON request body into a struct with its `json` tags (malformed JSON answers 400). It does not read form or query input:

```go
type SearchInput struct {
	Query string `json:"q"`
	Page  int    `json:"page"`
}

func search(c *http.Ctx) error {
	in, err := http.BindJSON[SearchInput](c)
	if err != nil {
		return err
	}
	return c.JSON(200, in)
}
```

To validate at the same time, use a [form request](validation.md#form-requests).

### Old input

After a failed validation the input is flashed to the session, so a form can be filled again. `c.Old("email")` reads it; in templates, use `old("email")`.

## Cookies

```go
v, ok := c.Cookie("theme")
c.SetCookie(http.NewCookie("theme", "dark", 60)) // 60 minutes
c.ExpireCookie("theme", "/", "")
```

`http.NewCookie(name, value, minutes)` uses the path `/`, `HttpOnly` and `SameSite=Lax`; set other fields, such as `Secure` or `Domain`, on the cookie it returns. A lifetime of 0 makes a session cookie.

Cookies set by the application are encrypted by the `web` group's `EncryptCookies` middleware; `c.Cookie` returns the decrypted value.

## Files

```go
func upload(c *http.Ctx) error {
	if !c.HasFile("photo") {
		return errors.Abort(422, "No photo.")
	}
	photo, err := c.FormFile("photo")
	if err != nil {
		return err
	}
	disk, err := app.Storage().Disk("public")
	if err != nil {
		return err
	}
	path, err := disk.PutFile(c, "photos", photo) // a hashed file name
	if err != nil {
		return err
	}
	return c.JSON(201, map[string]any{
		"path": path,
		"name": photo.ClientName(),
		"type": photo.MimeType(),
		"size": photo.Size(),
	})
}
```

A file input left empty is no input at all: browsers send it as an empty part without a file name, which Golara drops, so `c.HasFile` is false and the field is missing from `c.All()`. A rule such as `files.*` therefore checks only the files that were chosen.

`c.FormFiles("photos")` returns every file of a multiple upload. See [File storage](../deeper/filesystem.md).

## Trusted proxies

Behind a load balancer, configure the proxies you trust so `c.IP()`, `c.Scheme()` and `c.Host()` use the `X-Forwarded-*` headers:

```go
func Configure(m *foundation.Middleware) {
	m.TrustProxies("10.0.0.0/8", "172.16.0.0/12")
}
```

API reference: [`http`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http).
