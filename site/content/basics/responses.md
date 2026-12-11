# Responses

A handler writes its response with a method of `*http.Ctx` and returns that method's error. Every response method takes the status code first.

## Strings, JSON and other bodies

```go
func examples(c *http.Ctx) error {
	switch c.Query("kind") {
	case "text":
		return c.String(200, "Hello World")
	case "html":
		return c.HTML(200, "<h1>Hello</h1>")
	case "json":
		return c.JSON(200, map[string]any{"name": "Abigail", "state": "CA"})
	case "jsonp":
		return c.JSONP(200, c.Query("callback"), map[string]any{"ok": true})
	case "bytes":
		return c.Blob(200, "image/png", []byte{0x89, 'P', 'N', 'G'})
	}
	return c.NoContent(204)
}
```

A Go value is encoded with `encoding/json`: struct fields need exported names and `json` tags. Strata models encode their own way (hidden attributes are left out); see [Serialization](../strata/serialization.md).

## Headers, status and cookies

`SetHeader`, `AddHeader` and `Status` return the `Ctx`, so they chain before the body is written:

```go
return c.SetHeader("Content-Type", "text/plain").
	SetHeader("X-Header-One", "Header Value").
	String(200, "Hello World")
```

```go
c.SetCookie(&stdhttp.Cookie{Name: "name", Value: "value", MaxAge: 3600, Path: "/"})
c.ExpireCookie("name", "/", "")
```

The `cache.headers` middleware sets `Cache-Control` and `ETag` headers for a group of routes: `.Middleware("cache.headers:public;max_age=2628000;etag")`.

## Redirects

`routing.Redirect(c)` builds a redirect; `Send` writes it.

```go
return routing.Redirect(c).To("/home/dashboard").Send()
```

```go
// To a named route, with parameters.
routing.Redirect(c).Route("profile", map[string]any{"id": 1})

// Back to the previous page, with the form input (after a failed form).
routing.Redirect(c).Back().WithInput()

// To an external domain.
routing.Redirect(c).Away("https://www.google.com")

// To the page the user wanted before logging in.
routing.Redirect(c).Intended("/dashboard")

// With a flashed session message.
routing.Redirect(c).Route("posts.index").With("status", "Post created!")
```

The default status is 302; `Status(301)` changes it. For a plain redirect, `c.Redirect(302, "/target")` writes one directly.

## Views

```go
return c.View(200, "greeting", map[string]any{"name": "James"})
```

With `golara gen views`, each template also has a typed function and data struct; `http.RenderView` renders one with compile-time-checked data. See [Views](views.md).

## Files and downloads

```go
func files(c *http.Ctx) error {
	if c.Query("download") != "" {
		// Content-Disposition: attachment; filename="invoice.pdf"
		return c.Download("storage/app/invoices/42.pdf", "invoice.pdf")
	}
	// Shown in the browser, with the type from the extension.
	return c.File("storage/app/photos/1.jpg")
}
```

Files on a storage disk are served with the disk's `Download` and `Serve` methods; see [File storage](../deeper/filesystem.md).

## Streaming

`Stream` sends the headers, then lets a function write the body:

```go
return c.Stream(200, "text/plain", func(w io.Writer) error {
	for i := range 3 {
		if _, err := fmt.Fprintf(w, "line %d\n", i); err != nil {
			return err
		}
	}
	return nil
})
```

`http.StreamJSON` writes a sequence as a JSON array, flushing after each item, so a large result never sits in memory:

```go
func export(c *http.Ctx) error {
	return http.StreamJSON(c, 200, slices.Values([]string{"a", "b", "c"}))
}
```

### Server-sent events

```go
return c.EventStream(func(send func(http.Event) error) error {
	for i := range 10 {
		if err := send(http.Event{Event: "tick", Data: map[string]int{"n": i}}); err != nil {
			return err // the client has gone
		}
		time.Sleep(time.Second)
	}
	return nil
})
```

## After the response

Work that does not need to delay the response, such as sending a metric, can run after it has been sent:

```go
c.AfterResponse(func(c *http.Ctx) {
	slog.Info("response sent", "path", c.Path())
})
```

For longer work, dispatch a [queued job](../deeper/queues.md) instead.
