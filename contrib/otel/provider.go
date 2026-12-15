package otel

import (
	"context"
	stdhttp "net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http/client"
)

// ScopeName is the instrumentation scope of the provider's spans.
const ScopeName = "github.com/samehelhawary/golara-framework/contrib/otel"

// Provider traces the application. Boot builds the tracer provider from
// the OTEL_* variables (see Config), sets it and the W3C trace context
// propagator as the globals, wraps the HTTP kernel, names request spans
// after their routes, and adds the spans of database queries, queued
// jobs and outgoing HTTP requests, and the trace ids on log records. With OTEL_SDK_DISABLED=true or OTEL_TRACES_EXPORTER=none
// it does nothing. The spans are flushed when the application
// terminates.
//
//	foundation.Configure(...).WithProviders(otel.Provider{})
type Provider struct {
	// Exporter replaces the exporter that OTEL_TRACES_EXPORTER chooses.
	Exporter sdktrace.SpanExporter
	// TracerProvider replaces the tracer provider the provider builds
	// (Exporter is then unused), as tests do with an in-memory recorder.
	// The provider does not shut it down.
	TracerProvider trace.TracerProvider
	// Filter, when set, decides which requests are traced: it returns
	// false for those that are not, such as health checks.
	Filter func(r *stdhttp.Request) bool
	// SkipQueries, SkipJobs, SkipClient and SkipLogs turn off the spans
	// of database queries, of queued jobs, of outgoing HTTP requests, and
	// the trace ids on log records.
	SkipQueries, SkipJobs, SkipClient, SkipLogs bool
}

var _ foundation.Booter = Provider{}

// tracing is what the provider built: the tracer provider, its tracer
// and the propagator.
type tracing struct {
	tp     trace.TracerProvider
	tracer trace.Tracer
	prop   propagation.TextMapPropagator
}

// Register does nothing: the provider needs the router, the database and
// the queue, which it uses in Boot.
func (Provider) Register(context.Context, *foundation.App) error { return nil }

func (p Provider) setup(ctx context.Context, app *foundation.App) (*tracing, error) {
	prop := propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{})
	if p.TracerProvider != nil {
		return &tracing{tp: p.TracerProvider, tracer: p.TracerProvider.Tracer(ScopeName), prop: prop}, nil
	}
	exportDotEnv(app.Env())
	get := envLookup(app.Env())
	cfg := configFrom(get, config.Get[string](app.Config(), "app.name"))
	if cfg.Disabled {
		return nil, nil
	}
	exp := p.Exporter
	if exp == nil {
		var err error
		if exp, err = newExporter(ctx, cfg.Exporter, get); err != nil || exp == nil {
			return nil, err
		}
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(cfg.ServiceName), semconv.DeploymentEnvironmentName(app.Environment())),
		resource.WithFromEnv(), // OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES win
		resource.WithTelemetrySDK(),
		resource.WithHost(),
	)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	app.Terminating(tp.Shutdown)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(prop)
	return &tracing{tp: tp, tracer: tp.Tracer(ScopeName), prop: prop}, nil
}

// Boot builds the tracer provider, wraps the HTTP kernel, names request
// spans after their routes, and adds the spans of queries, jobs and
// outgoing requests.
func (p Provider) Boot(ctx context.Context, app *foundation.App) error {
	t, err := p.setup(ctx, app)
	if err != nil || t == nil {
		return err
	}
	opts := []otelhttp.Option{otelhttp.WithTracerProvider(t.tp), otelhttp.WithPropagators(t.prop)}
	if p.Filter != nil {
		opts = append(opts, otelhttp.WithFilter(otelhttp.Filter(p.Filter)))
	}
	app.WrapHandler(otelhttp.NewMiddleware("http.server", opts...))
	app.Router().Use(routeMiddleware())
	if db := app.DB(); db != nil && !p.SkipQueries {
		traceQueries(db, t.tracer)
	}
	if q := app.Queue(); q != nil && !p.SkipJobs {
		traceJobs(q, t)
	}
	if lm := app.LogManager(); lm != nil && !p.SkipLogs {
		lm.ShareContextFunc(logAttrs)
	}
	if f := client.Default(); f != nil && !p.SkipClient {
		f.GlobalMiddleware(func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
			return otelhttp.NewTransport(next, otelhttp.WithTracerProvider(t.tp), otelhttp.WithPropagators(t.prop))
		})
	}
	return nil
}
