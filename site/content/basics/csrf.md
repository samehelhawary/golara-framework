# CSRF protection

Routes in the `web` middleware group are protected against cross-site request forgery. Each session holds a random token; every `POST`, `PUT`, `PATCH` or `DELETE` request must send it back, or it is rejected with 419 "CSRF token mismatch.".

## Sending the token

In a Katana form, `@csrf` writes a hidden `_token` field:

```html
<form method="POST" action="/profile">
    @csrf
    <input name="name">
</form>
```

In a handler, `c.CSRFToken()` returns the token. JavaScript clients can send it in an `X-CSRF-TOKEN` header, read from a meta tag:

```html
<meta name="csrf-token" content="{{ katana.CSRFToken(w) }}">
```

The middleware also sets an encrypted `XSRF-TOKEN` cookie; HTTP libraries that read it and send it back in an `X-XSRF-TOKEN` header (as Axios and Angular do) work without configuration.

## Excluding paths

Webhooks from other services cannot send the token. Exclude their paths:

```go
func Configure(m *foundation.Middleware) {
	m.ValidateCSRFTokens("stripe/*", "https://example.com/hooks/*")
}
```

Or register such routes outside the `web` group.

## Origin checks

`m.PreventRequestForgery` configures the check further, for example to also verify the `Origin` header against the application URL:

```go
func Configure(m *foundation.Middleware) {
	m.PreventRequestForgery(func(cfg *middleware.CSRFConfig) {
		cfg.Except = append(cfg.Except, "webhooks/*")
	})
}
```

While tests run, the check is skipped, as in the source framework.
