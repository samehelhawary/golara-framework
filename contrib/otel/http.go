package otel

import (
	stderrors "errors"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

// routeMiddleware is global router middleware: once the request was
// routed, it names the request's span after the route ("GET
// /posts/{post}") and sets http.route, which otelhttp cannot know, and
// records the handler's error on the span unless it is an HTTP error
// below 500 (a 404, a validation failure).
func routeMiddleware() http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			err := next(c)
			span := trace.SpanFromContext(c)
			if !span.IsRecording() {
				return err
			}
			if r := c.Route(); r != nil && r.URI() != "" {
				route := attribute.String("http.route", r.URI())
				span.SetName(c.R.Method + " " + r.URI())
				span.SetAttributes(route)
				if l, ok := otelhttp.LabelerFromContext(c); ok {
					l.Add(route)
				}
			}
			if err != nil {
				var he *errors.HTTPError
				if !stderrors.As(err, &he) || he.Status >= 500 {
					span.RecordError(err)
				}
			}
			return err
		}
	}
}
