# Tracing

Tracing shows where a request spends its time: the queries it ran, the HTTP calls it made, the jobs it dispatched, and how long each took. The `contrib/otel` module traces a Golara application with [OpenTelemetry](https://opentelemetry.io), the standard that Jaeger, Grafana Tempo, Honeycomb, Datadog and most other tracing tools read.

It is a separate Go module, so applications that do not trace do not compile the OpenTelemetry SDK:

```sh
go get github.com/samehelhawary/golara-framework/contrib/otel
```

## Setup

Add the provider:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/otel"

func Builder() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithRouting(routes.Web).
		WithProviders(otel.Provider{})
}
```

Then point it at a collector with the standard OpenTelemetry environment variables, in the environment or in `.env`:

```ini
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
OTEL_SERVICE_NAME=blog
```

In development, [`golara dock:add jaeger`](../getting-started/dock.md) runs Jaeger next to the application and sets `OTEL_EXPORTER_OTLP_ENDPOINT`. Open <http://localhost:16686> to see the traces.

## What is traced

| Span | Name | Recorded |
|---|---|---|
| Each HTTP request | The method and the route: `GET /posts/{post}` | The status, the route, the URL path, the client address. A trace started by the caller (a `traceparent` header) continues. A handler error that answers 500 is recorded on the span; a 404 or a validation failure is not |
| Each database query of a request or a job | The operation and the first table: `SELECT posts` | The SQL text with its `?` placeholders, never the bound values; the driver, the database and the connection name. Queries outside a trace, such as migrations, are not recorded |
| Each outgoing request of the [HTTP client](http-client.md) | The method: `GET` | The URL, the status. The request carries a `traceparent` header, so the service it calls continues the trace |
| Each queued job | The job's name | The queue, the connection, the attempt. The job's payload carries the trace of the code that dispatched it, so the job's span belongs to the request's trace even on another machine, hours later. A job's error is recorded on its span |

Every record written through the [log channels](../basics/logging.md) with the request's or the job's context gets `trace_id` and `span_id` attributes, so you can go from a log line to its trace:

```go ignore
log.Info(c, "order placed", "order", order.ID)
// {"msg":"order placed","order":42,"trace_id":"4bf92f35...","span_id":"00f067aa..."}
```

The functions of `log/slog` itself, such as `slog.InfoContext`, write to Go's default logger, not to the channels, and get no trace ids.

## Your own spans

The provider sets the global tracer provider, so add spans with the OpenTelemetry API. Pass the request (`c`) or the job's context, and the span becomes a child of the request's or the job's:

```go ignore
import "go.opentelemetry.io/otel"

func (InvoiceController) Show(c *http.Ctx) error {
	ctx, span := otel.Tracer("blog").Start(c, "render invoice")
	defer span.End()

	pdf, err := invoices.Render(ctx, c.Param("invoice"))
	// ...
}
```

## Configuration

The provider reads the standard variables; those in `.env` count too. The ones you are most likely to set:

| Variable | Default | Meaning |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `https://localhost:4318` | The collector, over OTLP/HTTP. A local one such as Jaeger usually needs `http://` |
| `OTEL_EXPORTER_OTLP_HEADERS` | | Headers sent to the collector, such as an API key: `x-honeycomb-team=...` |
| `OTEL_SERVICE_NAME` | `app.name` | The application's name in the traces |
| `OTEL_RESOURCE_ATTRIBUTES` | | More attributes of the application, such as `service.version=1.4.2` |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | Which traces to keep. `parentbased_traceidratio` with `OTEL_TRACES_SAMPLER_ARG=0.1` keeps one in ten |
| `OTEL_TRACES_EXPORTER` | `otlp` | `otlp`, `console` (print the spans) or `none` (trace nothing) |
| `OTEL_SDK_DISABLED` | `false` | `true` turns tracing off |

The exporter speaks OTLP over HTTP (port 4318), which every collector accepts. For gRPC, or any other exporter, pass your own:

```go ignore
exp, err := otlptracegrpc.New(ctx)
// ...
otel.Provider{Exporter: exp}
```

The provider's other fields:

| Field | Meaning |
|---|---|
| `Filter` | A function of the `net/http` request that returns false for requests not to trace, such as a health check |
| `SkipQueries`, `SkipJobs`, `SkipClient`, `SkipLogs` | Turn off the query spans, the job spans, the outgoing request spans, or the ids on log records |
| `TracerProvider` | Use this tracer provider instead of building one. The provider then neither sets the globals nor shuts it down |

The spans are sent in batches in the background and flushed when the application shuts down, so the last ones are not lost when a worker or a command ends.

## Testing

Turn tracing off in `.env.testing`:

```ini
OTEL_SDK_DISABLED=true
```

Without it, each test that boots the application waits for a collector when it shuts down and fails with `context deadline exceeded`. Applications created with golara v1.7.2 or later have the line already; add it to older ones. It does not affect a provider with a `TracerProvider` of its own, as below.

To check the spans in a test, give the provider an in-memory recorder:

```go ignore
import (
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

rec := tracetest.NewSpanRecorder()
tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
// Build the application with otel.Provider{TracerProvider: tp}, send a request, then:
for _, s := range rec.Ended() {
	t.Log(s.Name())
}
```

## Compared with Laravel

The Laravel framework does not export OpenTelemetry traces itself; that comes from community packages or an APM agent installed in PHP. Golara's provider follows the OpenTelemetry conventions for HTTP, database and messaging spans, so any OpenTelemetry tool shows them without configuration.
