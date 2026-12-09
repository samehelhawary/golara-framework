// Package client is Golara's HTTP client, the equivalent of the source
// framework's Http facade: fluent requests over net/http with retries,
// timeouts, middleware, pools and fakes for tests.
//
//	resp, err := client.New().
//		WithToken(token).
//		Retry(3, 100*time.Millisecond).
//		Timeout(5*time.Second).
//		Get(ctx, "https://api.example.com/users", client.Query{"page": 2})
//
// As in the source framework, a 4xx or 5xx response is not an error: check
// resp.Failed, or call Throw (on the request or the response) to get a
// *RequestError. Requests that get no response return a *ConnectionError.
//
// A Factory holds the shared transport, global options and middleware,
// event callbacks and fakes; the package functions (New, Get, Post, Fake,
// ...) use a default factory.
//
// # Fakes
//
// Fakes answer at the transport level, so middleware, retries and Throw
// behave as for real requests:
//
//	f := client.Fake(t, client.FakeMap{
//		"github.com/*": client.ResponseOf(map[string]any{"ok": true}),
//		"*":            client.Sequence().PushStatus(500).Push("ok"),
//	})
//	// ... code under test ...
//	f.AssertSent(t, func(r *client.Request, _ *client.Response) bool {
//		return r.URL() == "https://github.com/x" && r.HasHeader("Authorization")
//	})
//
// # Pools
//
//	res := client.RunPool(ctx, func(p *client.Pool) {
//		p.As("users").Get(ctx, usersURL)
//		p.As("posts").Get(ctx, postsURL)
//	}, client.Concurrency(4))
//	users := res.Response("users")
package client
