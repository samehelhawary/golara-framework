# Error handling

<!-- go:prelude
func sendWelcome(c *http.Ctx) error { return nil }
type PaymentDeclinedError struct{ Reason string }

func (e *PaymentDeclinedError) Error() string { return e.Reason }
-->

A handler that fails returns an `error`. The application's error handler, `*errors.Handler`, decides whether to **report** it (log it) and how to **render** it (an HTTP response). Panics in handlers are recovered and handled the same way.

Import Golara's `errors` package in place of the standard one: it re-exports `New`, `Is`, `As`, `Join`, `Errorf` and `Unwrap`, and adds HTTP errors.

## HTTP errors

```go
func show(c *http.Ctx) error {
	if c.Param("id") == "0" {
		return errors.Abort(404)                     // "Not Found"
	}
	if c.Query("token") == "" {
		return errors.Abort(403, "No token.")
	}
	if err := errors.AbortIf(c.Query("locked") != "", 423); err != nil {
		return err
	}
	return errors.HTTP(503, "Try later.").WithHeader("Retry-After", "60")
}
```

`errors.HTTP` returns a `*errors.HTTPError`, which carries a status, a message, headers and an optional cause (`Err`, reported but never shown). Any error type with a `StatusCode() int` method is rendered with that status; `errors.StatusOf(err)` finds it, 500 when there is none.

Framework errors already carry their status: a model not found is 404, a failed validation 422, a denied authorization 403, a CSRF mismatch 419, a throttled request 429.

## Rendering

By default an error is rendered:

- as JSON (`{"message": "..."}`) when the request wants JSON;
- otherwise as an HTML page. When a view named `errors.<status>` (`resources/views/errors/404.katana.html`), `errors.4xx` or `errors.5xx` exists, it is rendered with the props `status`, `message` and `error`. Otherwise a minimal built-in page is used.

An error with an HTTP status shows its message. Any other error is a 500 with the message "Server Error", so internal details never reach the client, unless `APP_DEBUG` is on: then the error type, message and stack trace are shown.

### Custom rendering

Configure the handler in the builder:

```go
type PaymentDeclinedError struct{ Reason string }

func (e *PaymentDeclinedError) Error() string { return "payment declined: " + e.Reason }

func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithExceptions(func(h *errors.Handler) {
			http.Render(h, func(c *http.Ctx, err *PaymentDeclinedError) error {
				return c.JSON(402, map[string]string{"message": err.Reason})
			})
			http.ShouldRenderJSONWhen(h, func(c *http.Ctx, err error) bool {
				return c.Is("api/*") || c.ExpectsJSON()
			})
		})
}
```

A renderer that returns `nil` without writing declines, and the next step runs. An error type can also render itself with a `Render(c *http.Ctx) error` method, as validation errors, authentication errors and `http.AbortWith` responses do.

The order is: the renderers registered with `http.Render`, in registration order; then the error's own `Render` method; then the default rendering. A renderer therefore replaces the response of a self-rendering error, which is how an application changes what a failed validation or an unauthenticated request looks like:

```go
func Unauthenticated(h *errors.Handler) {
	http.Render(h, func(c *http.Ctx, err *auth.AuthenticationError) error {
		if c.Is("api/*") {
			return c.JSON(401, map[string]string{"message": "Sign in first."})
		}
		return nil // declines: the error renders itself (redirect to the login page)
	})
}
```

A renderer registered for a broad type, such as `error` itself, receives these errors too. Return `nil` from it for the errors it does not mean to replace.

## Reporting

Reported errors are logged on the default log channel at the error level, with the error type and the request context (and the stack, for panics). These are not reported: `*errors.HTTPError` values (whatever their status), authentication and authorization failures, and any error type with a `ShouldntReport()` method.

CSRF mismatches are HTTP errors, so they are not reported either. Unlike the source framework, validation errors and model-not-found errors are reported. To keep them out of the logs:

```go
func Quiet(h *errors.Handler) {
	errors.DontReport[*validation.Error](h)
	h.DontReportWhen(func(err error) bool {
		return errors.Is(err, strata.ErrModelNotFound)
	})
}
```

```go
func Exceptions(h *errors.Handler) {
	// Do not report this type.
	errors.DontReport[*PaymentDeclinedError](h)

	// Report this type yourself; returning false also logs it as usual.
	errors.Report(h, func(ctx context.Context, err *PaymentDeclinedError) bool {
		slog.WarnContext(ctx, "declined", "reason", err.Reason)
		return true
	})

	// Log a type at another level.
	errors.Level[*PaymentDeclinedError](h, slog.LevelWarn)

	// Report at most 100 of a type a minute.
	errors.ThrottleUsing(h, func(ctx context.Context, err *PaymentDeclinedError) errors.Throttle {
		return errors.PerMinute(100)
	})

	// Add attributes to every log entry.
	h.Context(func(ctx context.Context, err error) []slog.Attr {
		return []slog.Attr{slog.String("release", "1.4.0")}
	})

	// Report the same error value only once.
	h.DontReportDuplicates()
}
```

An error type can carry its own log attributes with a `ReportContext() []slog.Attr` method, or report itself with `Report(ctx context.Context) bool`.

To report an error without failing the request, call the handler directly:

```go
if err := sendWelcome(c); err != nil {
	app.Report(c, err)
}
```

## Mapping errors

`errors.Map` converts an error type into another before it is reported and rendered:

```go
func Mapping(h *errors.Handler) {
	errors.Map(h, func(err *PaymentDeclinedError) error {
		return errors.HTTP(402, err.Reason)
	})
}
```

## Panics

A panic in a handler is recovered and handled as an `*errors.PanicError` (500, reported with the stack). In goroutines you start yourself, nothing recovers panics for you; `defer errors.Recover(&err)` turns a panic into an error in a function that returns one.

API reference: [`errors`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/errors).
