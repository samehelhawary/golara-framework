# Throttle login attempts by email and IP

Use this to slow down password guessing on the sign-in form. The starter from `golara new --auth` already throttles each address; this page shows what it does, adds a limit per IP across all addresses, and tests both.

## What the starter does

`app/http/requests/login_request.go` holds the login form request. Its `Authenticate` method, called by `AuthenticatedSessionController.Store` after validation, uses the application's [rate limiter](../deeper/rate-limiting.md#limiting-anything) with one key per address and client IP:

```go group=login
func (r *LoginRequest) throttleKey(c *http.Ctx) string {
	return str.Transliterate(str.Lower(r.Email), "?", false) + "|" + c.IP()
}
```

- Before trying the password, `TooManyAttempts(c, key, 5)` checks the count. Once five attempts failed, the request fails with a validation error on `email`, built from the `auth.throttle` line: "Too many login attempts. Please try again in 60 seconds." The seconds come from `AvailableIn`, so they count down.
- A failed attempt calls `Hit(c, key, time.Minute)`; the count expires a minute after the first failure.
- A successful one calls `Clear(c, key)`, so a user who mistypes four times and then gets it right starts again from zero.

The address is lowercased and transliterated, so `Ann@Example.com` and `ann@example.com` share a count.

## Add a limit per IP

The key above lets one machine try five passwords for each of a thousand addresses. A second key, the IP alone, with a higher limit stops that. Replace `Authenticate` and move the lockout response into a function both checks use:

```go group=login
// maxAttempts is how many failed sign-ins an address and IP may make per
// minute; maxAttemptsPerIP is how many one IP may make for any addresses.
const (
	maxAttempts      = 5
	maxAttemptsPerIP = 20
)

func (r *LoginRequest) Authenticate(c *http.Ctx) error {
	limiter := foundation.FromContext(c).RateLimiter()
	key, ipKey := r.throttleKey(c), "login|"+c.IP()
	if err := ensureNotLimited(c, limiter, key, maxAttempts); err != nil {
		return err
	}
	if err := ensureNotLimited(c, limiter, ipKey, maxAttemptsPerIP); err != nil {
		return err
	}
	ok, err := auth.Attempt(c, auth.Credentials{"email": r.Email, "password": r.Password}, c.Boolean("remember"))
	if err != nil {
		return err
	}
	if !ok {
		for _, k := range []string{key, ipKey} {
			if _, err := limiter.Hit(c, k, time.Minute); err != nil {
				return err
			}
		}
		return validation.NewError(map[string][]string{"email": {translation.T(c, "auth.failed")}})
	}
	return limiter.Clear(c, key)
}

// ensureNotLimited fails with the "auth.throttle" message, and dispatches
// auth.Lockout, when key has used its attempts.
func ensureNotLimited(c *http.Ctx, limiter *ratelimit.Limiter, key string, max int) error {
	limited, err := limiter.TooManyAttempts(c, key, max)
	if err != nil || !limited {
		return err
	}
	if err := auth.Fire(c, foundation.FromContext(c).Events(), auth.Lockout{Request: c}); err != nil {
		return err
	}
	wait, err := limiter.AvailableIn(c, key)
	if err != nil {
		return err
	}
	seconds := int(math.Ceil(wait.Seconds()))
	return validation.NewError(map[string][]string{"email": {translation.T(c, "auth.throttle", translation.Args{
		"seconds": strconv.Itoa(seconds),
		"minutes": strconv.Itoa(int(math.Ceil(float64(seconds) / 60))),
	})}})
}
```

Add `cache/ratelimit` to the imports. A success clears only the address key. Clearing the IP key too would let someone with one valid account reset the IP's count by signing in between guesses. `auth.Lockout` is an event the framework defines but leaves to the application to dispatch; listen for it to log or alert.

To change the wording, add `lang/en/auth.json` with your own `"throttle"` line, for example `"Too many attempts. Wait :seconds seconds and try again."`. The other `auth` lines keep the framework's text.

## Before you deploy

- `c.IP()` is the address of whatever connects to the application. Behind a load balancer that is the balancer, so every visitor would share one count and the per-IP limit would lock everyone out. Set `m.TrustProxies(...)` ([Deployment](../getting-started/deployment.md#configure-for-production)).
- The counts live in the cache store named by `cache.limiter` (the default store when it is empty). With more than one server, use a store they share, such as Redis or the database.

## Testing it

The fake clock makes the wait exact, and `WithServerVariables` sends the next requests from another IP. `newApp` and `createUser` are the helpers of the starter's `tests/feature/auth` package:

```go group=login
func login(app *gtest.App, email, password string) *gtest.Response {
	return app.Post("/login", map[string]any{"email": email, "password": password})
}

func TestLoginIsThrottledPerAddress(t *testing.T) {
	app := newApp(t)
	fake := gtest.FakeEvents(app, events.FakeOnly(events.Type[auth.Lockout]()))
	user := createUser(t, app)
	app.FreezeTime()

	for range 5 {
		login(app, user.Email, "wrong").AssertSessionHasErrors(map[string]any{
			"email": "These credentials do not match our records.",
		})
	}
	login(app, user.Email, "password").AssertSessionHasErrors(map[string]any{
		"email": "Too many login attempts. Please try again in 60 seconds.",
	})
	app.AssertGuest()
	events.AssertDispatched[auth.Lockout](t, fake)

	app.Travel(61 * time.Second)
	login(app, user.Email, "password").AssertRedirect("/dashboard")
}

func TestLoginIsThrottledPerIP(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	for i := range 20 {
		login(app, fmt.Sprintf("guess%d@example.com", i), "wrong")
	}
	login(app, user.Email, "password").AssertSessionHasErrors("email")
	app.AssertGuest()

	app.WithServerVariables(map[string]string{"REMOTE_ADDR": "203.0.113.9"})
	login(app, user.Email, "password").AssertRedirect("/dashboard")
}
```

## Related

- [Rate limiting](../deeper/rate-limiting.md): named limiters and the `throttle` middleware, which counts every request rather than failures.
- [Authentication](../security/authentication.md#starter): the rest of the starter.
- [Localization](../deeper/localization.md): language files.
- [HTTP tests](../testing/http.md#headers): `WithServerVariables`.

<!-- go:prelude
type LoginRequest struct {
	Email    string
	Password string
}

func newApp(t *testing.T) *gtest.App                         { return nil }
func createUser(t *testing.T, app *gtest.App) *struct{ Email string } { return nil }
-->
