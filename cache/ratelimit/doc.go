// Package ratelimit provides the rate limiter: fixed-window attempt
// counters kept in a Store, named limiters resolved per request, and the
// Limit values that describe them.
//
//	rl := ratelimit.New(ratelimit.NewMemoryStore())
//	rl.For("api", func(c *http.Ctx) []ratelimit.Limit {
//		return []ratelimit.Limit{ratelimit.PerMinute(60).By(c.IP())}
//	})
//
//	ok, err := rl.Attempt(ctx, "send-message:"+userID, 5, time.Minute, func() error {
//		return send()
//	})
//
// A window starts on the first hit of a key and lasts for the decay given
// to that hit; hits inside the window count towards the limit. The
// throttle middleware in http/middleware is built on this package.
package ratelimit
