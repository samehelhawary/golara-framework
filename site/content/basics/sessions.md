# Sessions

Sessions keep state between requests of the same browser. The session middleware runs in the `web` group: routes in it have a session, read with `c.Session()`.

## Configuration

The `session` configuration section is read from these variables:

| Variable | Default | Meaning |
|---|---|---|
| `SESSION_DRIVER` | `file` | `file`, `cookie`, `database`, `redis`, `memcached`, `dynamodb`, `array` or the name of a cache store |
| `SESSION_LIFETIME` | `120` | Idle minutes before the session expires |
| `SESSION_EXPIRE_ON_CLOSE` | `false` | Expire when the browser closes |
| `SESSION_ENCRYPT` | `false` | Encrypt the stored data |
| `SESSION_COOKIE` | `golara_session` | The cookie name |
| `SESSION_DOMAIN`, `SESSION_PATH`, `SESSION_SECURE_COOKIE`, `SESSION_SAME_SITE` | | Cookie attributes |

The `file` driver stores sessions in `storage/framework/sessions`. With several servers, use `database` (a `sessions` table: `go run ./cmd/app make:session-table`, then migrate) or `redis`. Each row of the `sessions` table also has the `user_id` of the signed-in user (empty for a guest), the IP address, the browser's user agent and the time of the last request, so you can list a user's sessions or end them.

## Using the session

```go
func profile(c *http.Ctx) error {
	s := c.Session()

	s.Put("theme", "dark")
	theme, ok := s.Get("theme") // an any, and whether it was set
	if !ok {
		theme = "light"
	}
	if s.Has("cart") {
		s.Forget("cart")
	}
	visits, _ := s.Pull("visits") // get and remove
	all := s.All()

	return c.JSON(200, map[string]any{"theme": theme, "visits": visits, "keys": len(all)})
}
```

Values are stored as JSON. A struct put in the session comes back as a `map[string]any` on the next request, and numbers come back as `float64`, so store simple values or decode what you read.

### Flash data

Flash data is kept for the next request only, typically for status messages after a redirect:

```go
c.Session().Flash("status", "Task was successful!")

// Or while redirecting:
return routing.Redirect(c).Route("tasks.index").With("status", "Task was successful!").Send()
```

`Reflash()` keeps all flash data for one more request, `Keep("status")` keeps some of it, and `Now(key, value)` flashes for the current request only. In a template, show it with `@session("status") {{ value }} @endsession`.

### Regenerating the session ID

To prevent session fixation, regenerate the ID when the user's privileges change. Logging in through the `auth` package does it for you.

```go
if err := c.Session().Regenerate(); err != nil {
	return err
}
// Log out: clear the data and start a new session.
if err := c.Session().Invalidate(); err != nil {
	return err
}
```

`Regenerate` leaves the old session record to expire in the store. `RegenerateAndDestroy()` removes it at once.

## Sessions without the web group

API routes are stateless by default. Add the `web` group, or only the session middleware, to routes that need a session. `c.Session()` returns `nil` when no session middleware ran.

API reference: [`session`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/session).
