// Package otel traces a Golara application with OpenTelemetry: a span for
// each HTTP request, named after its route; spans for the database
// queries, outgoing HTTP requests and queued jobs it causes, with the
// trace carried to the worker in the job's payload; and the trace and
// span ids on every log record written with the request's or job's
// context.
//
// Install the provider; it is configured with the standard OTEL_*
// environment variables, which may be in .env:
//
//	foundation.Configure(...).WithProviders(otel.Provider{})
//
//	OTEL_SERVICE_NAME=blog                             # default: app.name
//	OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318  # the collector
//	OTEL_TRACES_SAMPLER=parentbased_traceidratio
//	OTEL_TRACES_SAMPLER_ARG=0.1
//
// The provider sets the global tracer provider and propagator, so
// application code adds its own spans with go.opentelemetry.io/otel:
//
//	ctx, span := otel.Tracer("blog").Start(ctx, "render invoice")
//	defer span.End()
package otel
