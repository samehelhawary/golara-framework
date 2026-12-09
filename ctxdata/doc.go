// Package ctxdata carries request- or job-scoped data in a context.Context:
// the Go equivalent of the source framework's Context facade
// (Log\Context\Repository).
//
// Data has two parts. Visible values are added to every log record written
// with the context, through the log package's handler. Hidden values travel
// with the context and are serialized with queued jobs, but never logged.
//
// The data is immutable. Every "write" returns a new context and leaves the
// parent unchanged, so concurrent goroutines never share mutable state. This
// replaces the source framework's mutable, per-request singleton (see
// ADR-0004). For example:
//
//	ctx = ctxdata.Add(ctx, "request_id", id)
//	ctx = ctxdata.AddHidden(ctx, "user_email", email)
//	log.Info(ctx, "order placed") // logs request_id, not user_email
//
// Values are kept in insertion order in a small slice that is copied on
// write. Contexts usually hold a handful of keys, so lookups are a short
// linear scan with no allocation.
//
// Dehydrate and Hydrate turn the data into JSON and back. The queue package
// uses them to carry context from the dispatcher to the worker (Phase 6).
package ctxdata
