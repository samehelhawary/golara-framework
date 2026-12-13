// Package errors provides Golara's typed errors and the error handler that
// decides how errors are reported.
//
// Golara treats errors as values (see ADR-0005). Handlers return an error, and
// one central Handler decides whether and how to report it. That replaces the
// source framework's exception handler and its configuration API (report,
// dontReport, map, level, context, throttle, dontReportDuplicates).
//
// The package re-exports the standard library helpers (Is, As, New, Join,
// Unwrap, Errorf), so one import covers both:
//
//	if errors.Is(err, os.ErrNotExist) { ... }
//	return errors.HTTP(404, "Post not found")
//
// Go errors carry no stack trace. WithStack records where an error was
// created, for the debug page, without changing how the error is matched,
// reported or rendered:
//
//	return errors.WithStack(fmt.Errorf("load order %d: %w", id, err))
//
// Rendering errors as HTTP responses (render callbacks, JSON detection,
// dontFlash) is added in Phase 2 together with the http package, because a
// renderer needs the request context.
package errors
