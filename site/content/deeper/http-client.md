# HTTP client

The `http/client` package is Laravel's `Http` facade: fluent requests over `net/http`, with retries, timeouts, pools and fakes for tests.

## Making requests

```go group=hc
func fetchUsers(ctx context.Context) error {
	resp, err := client.Get(ctx, "https://api.example.com/users", client.Query{"page": 2})
	if err != nil {
		return err // no response: a connection error or a timeout
	}
	defer resp.Close()

	if resp.Failed() { // 4xx or 5xx
		return resp.Throw()
	}
	name := resp.JSON("data.0.name") // dot notation into the decoded JSON
	log.Info(ctx, "first user", "name", name, "status", resp.Status())
	return nil
}
```

As in Laravel, a 4xx or 5xx response is **not** an error: check `resp.Failed()`, `resp.Successful()` or a specific status (`resp.NotFound()`), or call `Throw` to turn it into a `*client.RequestError`. A request that gets no response returns a `*client.ConnectionError`.

### Building a request

`client.New()` starts a request that you configure before sending:

```go group=hc
type Created struct {
	ID int `json:"id"`
}

func createUser(ctx context.Context, token string) (Created, error) {
	var out Created
	resp, err := client.New().
		BaseURL("https://api.example.com").
		WithToken(token).
		AcceptJSON().
		Timeout(5*time.Second).
		Retry(3, 100*time.Millisecond).
		Post(ctx, "/users", map[string]any{"name": "Steve", "role": "Network Administrator"})
	if err != nil {
		return out, err
	}
	defer resp.Close()
	if err := resp.Throw(); err != nil {
		return out, err
	}
	return out, resp.Decode(&out)
}
```

- The body is sent as JSON by default; `AsForm()` sends a form and `AsMultipart()` with `Attach(...)` uploads files.
- Headers: `WithHeader`, `WithHeaders`, `WithToken`, `WithBasicAuth`, `WithDigestAuth`, `WithUserAgent`.
- `Retry(times, sleep)` retries failed connections and server errors; `Throw()` on the request returns an error for failed responses directly from `Post`. With `Retry`, a failed response also comes back as a `*client.RequestError` once no more attempts are made, including one that `client.RetryWhen` declined to retry, such as a 404; the response is returned beside the error. Add `client.RetryThrow(false)` to get it as a plain response instead, as Laravel's `retry(..., throw: false)` does.
- `Sink(w)` writes the body to a writer, and `Stream` reads it as it arrives.

## Concurrent requests

```go group=hc
func dashboard(ctx context.Context) error {
	res := client.RunPool(ctx, func(p *client.Pool) {
		p.As("users").Get(ctx, "https://api.example.com/users")
		p.As("posts").Get(ctx, "https://api.example.com/posts")
	}, client.Concurrency(4))

	users := res.Response("users")
	if users == nil || users.Failed() {
		return errors.New("users unavailable")
	}
	return nil
}
```

## Global options and middleware

The default factory holds options and middleware shared by every request:

```go group=hc
func configureClient() {
	client.Default().GlobalOptions(func(p *client.PendingRequest) {
		p.WithUserAgent("blog/1.0").Timeout(10 * time.Second)
	})
}
```

`WithMiddleware` (on one request) and `GlobalMiddleware` take `net/http` round-tripper middleware.

## Testing

`client.Fake` answers requests in a test without network access, and records them for assertions:

```go group=hc
func TestFetch(t *testing.T) {
	f := client.Fake(t, client.FakeMap{
		"api.example.com/users*": client.ResponseOf(map[string]any{"data": []any{map[string]any{"name": "Ann"}}}),
		"*":                      client.ResponseOf("not found", 404),
	})

	if err := fetchUsers(context.Background()); err != nil {
		t.Fatal(err)
	}

	f.AssertSent(t, func(r *client.Request, _ *client.Response) bool {
		return strings.Contains(r.URL(), "page=2")
	})
}
```

`client.Sequence().Push(...).PushStatus(500)` answers successive requests with different responses, and `client.FailedConnection()` simulates a network failure. Fakes act at the transport level, so retries, middleware and `Throw` behave as with real requests.

API reference: [`http/client`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/client).
