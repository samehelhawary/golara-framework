package otel

import (
	"context"
	"encoding/json"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/samehelhawary/golara-framework/queue"
)

// PayloadKey is the job payload field that carries the trace context of
// the code that dispatched the job (traceparent, tracestate, baggage).
const PayloadKey = "otel"

// traceJobs puts the dispatching code's trace context in each payload,
// and runs each job in a span whose parent it is.
func traceJobs(q *queue.Manager, t *tracing) {
	q.CreatePayloadUsing(func(ctx context.Context, _, _ string, _ *queue.Payload) ([]queue.Field, error) {
		carrier := propagation.MapCarrier{}
		t.prop.Inject(ctx, carrier)
		if len(carrier) == 0 {
			return nil, nil
		}
		b, err := json.Marshal(carrier)
		if err != nil {
			return nil, err
		}
		return []queue.Field{{Key: PayloadKey, Value: b}}, nil
	})
	q.WrapJobs(func(ctx context.Context, connection string, job *queue.Job, run func(context.Context) error) error {
		if p, err := job.Payload(); err == nil {
			if raw, ok := p.Get(PayloadKey); ok {
				carrier := propagation.MapCarrier{}
				if json.Unmarshal(raw, &carrier) == nil {
					ctx = t.prop.Extract(ctx, carrier)
				}
			}
		}
		attrs := []attribute.KeyValue{
			attribute.String("messaging.system", "golara"),
			attribute.String("messaging.operation.type", "process"),
			attribute.String("messaging.destination.name", job.Queue()),
			attribute.String("golara.queue.connection", connection),
			attribute.Int("golara.job.attempts", job.Attempts()),
		}
		if id := job.UUID(); id != "" {
			attrs = append(attrs, attribute.String("messaging.message.id", id))
		}
		ctx, span := t.tracer.Start(ctx, job.ResolveName(), trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(attrs...))
		defer span.End()
		err := run(ctx)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		return err
	})
}
