// Package middleware provides the source framework's job middleware:
// WithoutOverlapping, RateLimited, ThrottlesExceptions, Skip, Release and
// FailOnException. A job lists them in its Middleware method:
//
//	func (j ImportCSV) Middleware() []queue.Middleware {
//		return []queue.Middleware{
//			middleware.WithoutOverlapping(j.FileID).ReleaseAfter(10 * time.Second),
//			middleware.RateLimited("imports"),
//		}
//	}
//
// The locks and counters live in the queue manager's cache store
// (queue.WithCache; the application's default store), so that every
// worker sharing the store shares them.
package middleware
