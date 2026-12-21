# Test code that calls an external API

Use this when your application talks to a third-party HTTP API and its tests must run without the network, quickly, and with the API's failures as well as its successes. The example is a small exchange-rate client. The [HTTP client](../deeper/http-client.md#testing) and [Mocking](../testing/mocking.md#http-client) pages list every fake and assertion; this page shows how they fit together.

## Wrap the API in a service

Put every call to the API behind one type. The rest of the application depends on its methods, and the tests have one place to point the fake at:

```go group=api
// Rates reads exchange rates from the rates API.
type Rates struct {
	BaseURL string
	Token   string
	Timeout time.Duration // per attempt; 3 seconds when zero
}

func (s Rates) request() *client.PendingRequest {
	return client.New().
		BaseURL(s.BaseURL).
		WithToken(s.Token).
		AcceptJSON().
		Timeout(cmp.Or(s.Timeout, 3*time.Second)).
		Retry(3, 500*time.Millisecond, client.RetryWhen(func(err error, _ *client.PendingRequest) bool {
			var failed *client.RequestError
			return !errors.As(err, &failed) || failed.Status() >= 500
		}))
}

// Rate returns how much one unit of from is worth in to.
func (s Rates) Rate(ctx context.Context, from, to string) (float64, error) {
	resp, err := s.request().Get(ctx, "/latest", client.Query{"base": from, "symbols": to})
	if err != nil {
		return 0, fmt.Errorf("rates: %w", err)
	}
	defer resp.Close()
	if err := resp.Throw(); err != nil {
		return 0, fmt.Errorf("rates: %w", err)
	}
	var body struct {
		Rates map[string]float64 `json:"rates"`
	}
	if err := resp.Decode(&body); err != nil {
		return 0, fmt.Errorf("rates: %w", err)
	}
	rate, ok := body.Rates[to]
	if !ok {
		return 0, fmt.Errorf("rates: no rate for %s", to)
	}
	return rate, nil
}
```

`RetryWhen` limits the retries to failed connections, timeouts and 5xx answers: a 4xx means the request itself is wrong, and sending it again does not help. When the attempts run out, the last failure comes back as the error, and so does a 4xx that `RetryWhen` declined to retry. An API whose 404 means "no such record" rather than a failure reads it with `client.RetryThrow(false)` added to `Retry`, then checks `resp.NotFound()` before `resp.Throw()`. The errors are wrapped with `%w`, so callers can still test them with `errors.As` and `errors.Is`.

Build the service from configuration, such as `services.rates.url` and `services.rates.token`, where the application uses it. Always pass on the context you were given: the test fakes travel in it.

## Fake the answers

`gtest.FakeHTTP` answers the requests made with the test application's context. A `client.FakeMap` matches URL patterns, the most specific first, so one fake can give each case its own answer. A `client.Sequence` answers successive requests in turn. `PreventStrayRequests` makes any request that matches no pattern fail with a `*client.StrayRequestError` instead of reaching the network. `gtest.FakeSleep` makes the pauses between retries return at once and records them:

```go group=api
func TestRate(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)
	sleeps := gtest.FakeSleep(app)
	api := gtest.FakeHTTP(app, client.FakeMap{
		"rates.example.com/latest?base=EUR*": client.ResponseOf(usd(1.08)),
		"rates.example.com/latest?base=GBP*": client.Sequence().PushStatus(503).PushFailedConnection().Push(usd(1.27)),
		"rates.example.com/*":                client.ResponseOf(map[string]any{"error": "unknown currency"}, 422),
	}).PreventStrayRequests()
	rates := Rates{BaseURL: "https://rates.example.com", Token: "t0k"}
	ctx := app.Context()

	if rate, err := rates.Rate(ctx, "EUR", "USD"); err != nil || rate != 1.08 {
		t.Fatalf("EUR: %v, %v", rate, err)
	}
	api.AssertSent(t, func(r *client.Request, _ *client.Response) bool {
		return r.URL() == "https://rates.example.com/latest?base=EUR&symbols=USD" &&
			r.HasHeader("Authorization", "Bearer t0k")
	})

	// A 503 and a failed connection are retried.
	if rate, err := rates.Rate(ctx, "GBP", "USD"); err != nil || rate != 1.27 {
		t.Fatalf("GBP: %v, %v", rate, err)
	}
	sleeps.AssertSequence(t, 500*time.Millisecond, 500*time.Millisecond)
	api.AssertSequencesAreEmpty(t)

	// A 422 is not.
	_, err := rates.Rate(ctx, "XXX", "USD")
	var failed *client.RequestError
	if !errors.As(err, &failed) || failed.Status() != 422 {
		t.Fatalf("XXX: %v", err)
	}
	api.AssertSentCount(t, 4) // a failed connection is not recorded
	sleeps.AssertSleptTimes(t, 2)
}

func usd(rate float64) map[string]any {
	return map[string]any{"rates": map[string]any{"USD": rate}}
}
```

The fake records each request that got an answer, so the assertions can check the URL, the query and the headers the service sent. A request whose connection failed is not recorded, as in Laravel: here the count is four, for five attempts. Listen for `client.ConnectionFailed` events to count those.

## Timeouts

A fake answers at once, so a timeout is stubbed as an error: a fake rule whose value is an error fails the request with that error, wrapped in a `*client.ConnectionError`, and `context.DeadlineExceeded` is what a request that ran out of time fails with. The test takes no time, whatever the service's timeout:

```go group=api
func TestRateTimesOut(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)
	gtest.FakeSleep(app)
	api := gtest.FakeHTTP(app, client.FakeMap{"rates.example.com/*": context.DeadlineExceeded})
	rates := Rates{BaseURL: "https://rates.example.com"}

	_, err := rates.Rate(app.Context(), "EUR", "USD")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want a timeout, got %v", err)
	}
	api.AssertNothingSent(t) // no attempt got an answer
}
```

To check that the timeout itself is set, the stub can wait for the request's own deadline instead: a `client.StubFunc` that returns `r.Raw().Context().Err()` once `r.Raw().Context().Done()` is closed. That waits in real time, not on the fake clock, so give the service a timeout of a few milliseconds in such a test.

## Without the test application

A unit test that does not boot the application can fake the client in a context of its own with `client.FakeContext(context.Background(), rules...)`, which returns the context to pass to the service and the fake to assert on. Like the application's fakes, it is safe in parallel tests; `client.Fake(t, rules...)`, which replaces the default client for the whole process, is not.

## Related

- [HTTP client](../deeper/http-client.md): requests, retries, pools and middleware.
- [Mocking](../testing/mocking.md#http-client): every HTTP fake rule and assertion, and the sleep fake.
- [Add a custom notification channel](notification-channel.md): a channel that posts to a webhook, tested the same way.

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }
-->
